package web

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"time"

	"meal-planner/internal/gcal"
)

// Connecting a Google calendar: to Google's page, and back.

type calendarState struct {
	session []byte
	until   time.Time
}

const calendarStateLasts = 15 * time.Minute

var calendarProblems = map[string]string{
	"calendar-old":     "That sign-in has expired. Connect the calendar again.",
	"calendar-refused": "Google didn't give the access. Connect again, and tick the box if there is one.",
	"calendar":         "That didn't work. Try again later.",
}

func (h *Handler) connectCalendar(w http.ResponseWriter, r *http.Request, s *session) {
	state, now := rand.Text(), h.Now()
	to, err := h.Planner.CalendarAuthURL(r.Context(), state)
	if err != nil {
		h.Log.Error("connecting the calendar", "err", err)
		h.redirect(w, r, "/settings?e=calendar", http.StatusSeeOther)
		return
	}
	h.mu.Lock()
	for k, x := range h.calendarStates {
		if now.After(x.until) {
			delete(h.calendarStates, k)
		}
	}
	if h.calendarStates == nil {
		h.calendarStates = map[string]calendarState{}
	}
	h.calendarStates[state] = calendarState{s.hash, now.Add(calendarStateLasts)}
	h.mu.Unlock()
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// calendarCallback is where Google sends the browser. Coming from another
// site, it doesn't bring the session's cookie (SameSite=Strict), so this only
// passes on to a page of our own that gets it.
func (h *Handler) calendarCallback(w http.ResponseWriter, r *http.Request) {
	headers(w)
	q := r.URL.Query()
	to := h.Prefix + "/calendar/finish?" + url.Values{"state": {q.Get("state")}, "code": {q.Get("code")}}.Encode()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html lang="en"><meta name="viewport" content="width=device-width"><title>meals</title><meta http-equiv="refresh" content="0;url=%[1]s"><p><a href="%[1]s">Continue</a></p></html>`, html.EscapeString(to))
}

func (h *Handler) finishCalendar(w http.ResponseWriter, r *http.Request, s *session) {
	q := r.URL.Query()
	h.mu.Lock()
	x, ok := h.calendarStates[q.Get("state")]
	delete(h.calendarStates, q.Get("state"))
	h.mu.Unlock()
	to := "/settings?m=calendar"
	// Once, and only for whoever started it: nobody can slip their own
	// calendar in.
	if !ok || !bytes.Equal(x.session, s.hash) || h.Now().After(x.until) {
		to = "/settings?e=calendar-old"
	} else if q.Get("code") == "" {
		to = "/settings?e=calendar-refused"
	} else if err := h.Planner.ConnectCalendar(r.Context(), q.Get("code"), s.Person.Name); err != nil {
		h.Log.Error("connecting the calendar", "err", err)
		if to = "/settings?e=calendar"; errors.Is(err, gcal.ErrRefused) {
			to = "/settings?e=calendar-refused"
		}
	}
	h.redirect(w, r, to, http.StatusSeeOther)
}

func (h *Handler) calendar(w http.ResponseWriter, r *http.Request, _ *session) {
	var err error
	to := "/settings?m=disconnected"
	switch r.PostForm.Get("do") {
	case "disconnect":
		err = h.Planner.DisconnectCalendar(r.Context())
	case "test":
		to, err = "/settings?m=calendar-test", h.Planner.TestCalendar(r.Context(), h.Now())
	default:
		http.Error(w, "There is no such thing to do.", http.StatusBadRequest)
		return
	}
	if err != nil {
		h.Log.Error("the calendar", "err", err)
		to = "/settings?e=calendar"
	}
	h.redirect(w, r, to, http.StatusSeeOther)
}
