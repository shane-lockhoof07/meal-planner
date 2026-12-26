package web

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"meal-planner/internal/planner"
)

// Changing the week by asking. The model can take minutes, so a request runs
// on its own while the page reloads, as a draft does. What it proposes waits
// here, in memory, until somebody accepts it, declines it or asks again; a
// restart forgets it, which loses nothing that was agreed.

type offer struct {
	ID, Ask string
	planner.Proposal
	before []planner.Exchange // what was said until this request
	made   time.Time
}

// offerLife: an old proposal is no longer what anybody has in mind.
const offerLife = 12 * time.Hour

// talkMax is how many earlier exchanges the model is told.
const talkMax = 4

var changeProblems = map[string]string{
	"length": "Say what to change in 1 to 200 characters.",
	"past":   "That week is over.",
	"old":    "That proposal isn't there any more. Ask again.",
	"stale":  "Not changed: the week was changed in the meantime. Ask again.",
	"gone":   "Not changed: one of those meals is already past.",
	"unsure": "Saving to Mealie failed halfway, and not everything could be put back. Look over the week before you try again.",
	"write":  "The change couldn't be saved to Mealie, so the week is as it was. Trying again is safe.",
}

// ended: the whole week is behind us.
func (h *Handler) ended(d time.Time) bool {
	return d.AddDate(0, 0, 6).Format(dateOnly) < h.Now().Format(dateOnly)
}

func (h *Handler) offerFor(start string) *offer {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.liveOffer(start)
}

// liveOffer is offerFor for who holds h.mu already.
func (h *Handler) liveOffer(start string) *offer {
	o := h.offers[start]
	if o != nil && time.Since(o.made) > offerLife {
		delete(h.offers, start)
		return nil
	}
	return o
}

func (h *Handler) askChange(w http.ResponseWriter, r *http.Request, _ *session) {
	d, ok := h.start(w, r)
	if !ok {
		return
	}
	start := d.Format(dateOnly)
	back := func(q string) { h.redirect(w, r, "/week/"+start+q+"#change", http.StatusSeeOther) }
	ask := strings.Join(strings.Fields(r.PostForm.Get("text")), " ")
	if n := len([]rune(ask)); n == 0 || n > maxRequest {
		back("?c=length")
		return
	}
	if h.ended(d) {
		back("?c=past")
		return
	}
	var before []planner.Exchange
	if o := h.offerFor(start); o != nil && (len(o.Changes) > 0 || o.Say != "") {
		// An answer to its question, or "not that, something with fish".
		before = append(slices.Clone(o.before), o.Exchange(o.Ask))
		before = before[max(0, len(before)-talkMax):]
	}
	h.mu.Lock()
	busy := len(h.drafting) > 0 || len(h.changing) > 0
	if !busy {
		h.changing[start] = true
		delete(h.changeFailed, start)
		delete(h.offers, start)
	}
	h.mu.Unlock()
	if busy {
		back("?m=busy")
		return
	}
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		ctx, cancel := context.WithTimeout(h.Base, planner.ChangeWait+time.Minute)
		defer cancel()
		x, err := h.Planner.ProposeChange(ctx, start, ask, h.Now().Format(dateOnly), before)
		if err != nil {
			h.Log.Error("working out a change", "err", err)
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.changing, start)
		if err != nil {
			h.changeFailed[start] = true
			return
		}
		h.offers[start] = &offer{ID: NewToken(), Ask: ask, Proposal: x, before: before, made: time.Now()}
	}()
	back("")
}

func (h *Handler) answerChange(w http.ResponseWriter, r *http.Request, _ *session) {
	d, ok := h.start(w, r)
	if !ok {
		return
	}
	start := d.Format(dateOnly)
	back := func(q string) { h.redirect(w, r, "/week/"+start+q, http.StatusSeeOther) }
	h.mu.Lock()
	o := h.liveOffer(start)
	if o != nil && o.ID == r.PostForm.Get("offer") {
		delete(h.offers, start) // taken out first: two taps make one change
	} else {
		o = nil
	}
	h.mu.Unlock()
	switch {
	case o == nil:
		back("?c=old#change")
	case r.PostForm.Get("answer") != "yes":
		back("#change")
	default:
		err := h.Planner.ApplyChange(r.Context(), start, h.Now().Format(dateOnly), o.Proposal)
		if err == nil {
			back("?m=swapped")
			return
		}
		h.Log.Error("making a proposed change", "err", err)
		for is, c := range map[error]string{planner.ErrStale: "stale", planner.ErrPast: "gone", planner.ErrUnsure: "unsure"} {
			if errors.Is(err, is) {
				back("?c=" + c + "#change")
				return
			}
		}
		h.mu.Lock()
		if h.offers[start] == nil {
			h.offers[start] = o
		}
		h.mu.Unlock()
		back("?c=write#change")
	}
}
