package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"meal-planner/internal/plan"
	"meal-planner/internal/planner"
)

// Versions of recipes: asked for here, or written in the night after the
// draft. What the model writes is stored, so it can be read at leisure.

// versionsWait is for a whole week, two versions of some recipes.
const versionsWait = 90 * time.Minute

func (h *Handler) writeVersions(w http.ResponseWriter, r *http.Request, _ *session) {
	d, ok := h.start(w, r)
	if !ok {
		return
	}
	start, slot, kind := d.Format(dateOnly), r.PostForm.Get("slot"), r.PostForm.Get("kind")
	if h.ended(d) || slot != "" && (plan.SlotIndex(slot) < 0 || kind != planner.Simpler && kind != planner.Premade) || slot == "" && kind != "" {
		http.Error(w, "There is no such meal here.", http.StatusBadRequest)
		return
	}
	h.mu.Lock()
	busy := len(h.writing) > 0 || len(h.drafting) > 0
	if !busy {
		h.writing[start] = true
		delete(h.writingEnded, start)
	}
	h.mu.Unlock()
	if busy {
		h.redirect(w, r, "/week/"+start+"?m=busy", http.StatusSeeOther)
		return
	}
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		ctx, cancel := context.WithTimeout(h.Base, versionsWait)
		defer cancel()
		n, err := h.Planner.MakeVersions(ctx, start, slot, kind)
		said := fmt.Sprintf("Found %d.", n)
		switch {
		case errors.Is(err, planner.ErrBusy):
			said = "The model is busy with versions already. Try again later."
		case err != nil && n == 0:
			said = "That didn't work. Is the model available?"
		case n == 0:
			said = "Nothing worth changing this time."
		}
		if err != nil {
			h.Log.Error("writing versions", "err", err)
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.writing, start)
		h.writingEnded[start] = said
	}()
	h.redirect(w, r, "/week/"+start+"#versions", http.StatusSeeOther)
}

var versionProblems = map[string]string{
	"stale":  "Not used: the recipe or the plan has changed since it was written.",
	"gone":   "Not used: that meal is already past.",
	"unsure": "Saving to Mealie failed halfway, and not everything could be put back. Look over the week before you try again.",
	"write":  "It couldn't be saved to Mealie, so nothing has changed. Trying again is safe.",
}

func (h *Handler) version(w http.ResponseWriter, r *http.Request, s *session) {
	p := h.page(s, "Version")
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	v, err := h.Planner.Version(r.Context(), id)
	if errors.Is(err, planner.ErrGone) {
		http.Error(w, "That version isn't there any more.", http.StatusNotFound)
		return
	}
	if err != nil {
		h.Log.Error("reading a version", "err", err)
		http.Error(w, "The recipe can't be read from Mealie right now.", http.StatusBadGateway)
		return
	}
	p.Title, p.Week, p.Rewrite, p.Error = v.Name, v.Week, &v, versionProblems[r.URL.Query().Get("e")]
	h.render(w, http.StatusOK, "version", p)
}

func (h *Handler) answerVersion(w http.ResponseWriter, r *http.Request, _ *session) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	v, err := h.Store.Version(r.Context(), id)
	if err != nil {
		http.Error(w, "That version isn't there any more.", http.StatusNotFound)
		return
	}
	said := "version"
	if r.PostForm.Get("answer") == "yes" {
		err = h.Planner.AcceptVersion(r.Context(), id, h.Now().Format(dateOnly))
	} else {
		said, err = "declined", h.Planner.DeclineVersion(r.Context(), id)
	}
	switch {
	case err == nil:
		h.redirect(w, r, "/week/"+v.Week+"?m="+said, http.StatusSeeOther)
		return
	case errors.Is(err, planner.ErrGone):
		h.redirect(w, r, "/week/"+v.Week, http.StatusSeeOther)
		return
	}
	h.Log.Error("answering a version", "err", err)
	e := "write"
	for is, x := range map[error]string{planner.ErrStale: "stale", planner.ErrPast: "gone", planner.ErrUnsure: "unsure"} {
		if errors.Is(err, is) {
			e = x
		}
	}
	h.redirect(w, r, fmt.Sprintf("/version/%d?e=%s", id, e), http.StatusSeeOther)
}
