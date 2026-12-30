package web

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/planner"
	"meal-planner/internal/schedule"
)

// Cooking a meal: made for a phone beside the stove. Everything is on one page.
// The script keeps the screen on, runs the timers, remembers what is ticked and
// puts the questions in a window over the recipe; without it the forms work as
// they are.

//go:embed static/cook.js
var cookJS []byte

type cookPage struct {
	planner.CookView
	Here, Back string
	Waiting    bool // for an answer
	Warm       bool // the page says every minute that it's still open
	Embedded   bool // inside a dashboard; see embedded
}

// embedded lets a dashboard show a meal's page inside its own. The browser
// brings no sign-in there, so the address has a proof for that meal instead
// (planner.EmbedPath), and any site may be around it: one that doesn't have
// the address can't show it.
func (h *Handler) embedded(next handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		headers(w)
		w.Header().Del("X-Frame-Options")
		w.Header().Set("Content-Security-Policy", cookPolicy("http: https:"))
		proof := r.PathValue("proof")
		if !h.Planner.EmbedProof(r.PathValue("date"), r.PathValue("meal"), r.PathValue("until"), proof, h.Now()) {
			http.Error(w, "This page has expired. Close it and open the meal again.", http.StatusForbidden)
			return
		}
		s := session{CSRF: proof}
		if r.Method == http.MethodPost && !h.ownForm(w, r, &s) {
			return
		}
		next(w, r, &s)
	}
}

func cookPolicy(around string) string {
	return "default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors " + around + "; base-uri 'none'"
}

// here is the address of the page a request came from.
func here(r *http.Request, m planner.CookMeal) string {
	if proof := r.PathValue("proof"); proof != "" {
		return "/in/" + r.PathValue("until") + "/" + proof + cookPath(m)
	}
	return cookPath(m)
}

// warm has the model for cooking loaded, without keeping the page waiting.
func (h *Handler) warm() {
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		ctx, cancel := context.WithTimeout(h.Base, 15*time.Second)
		defer cancel()
		if err := h.Planner.Warm(ctx); err != nil {
			h.Log.Warn("loading the model for cooking", "err", err) // a question loads it too, only later
		}
	}()
}

// stillCooking is what an open page says every minute.
func (h *Handler) stillCooking(w http.ResponseWriter, _ *http.Request, _ *session) {
	h.warm()
	w.WriteHeader(http.StatusNoContent)
}

// cookMeal reads which meal an address is about.
func (h *Handler) cookMeal(r *http.Request) (planner.CookMeal, error) {
	if id := r.PathValue("recipe"); id != "" {
		return planner.CookMeal{Date: h.Now().Format(dateOnly), Meal: planner.MealNow, RecipeID: id}, nil
	}
	date, meal := r.PathValue("date"), r.PathValue("meal")
	if _, err := time.Parse(dateOnly, date); err != nil || meal != "lunch" && meal != "dinner" {
		return planner.CookMeal{}, planner.ErrNoCooking
	}
	return h.Planner.PlannedMeal(r.Context(), date, meal)
}

func cookPath(m planner.CookMeal) string {
	if m.Meal == planner.MealNow {
		return "/cook/recipe/" + url.PathEscape(m.RecipeID)
	}
	return "/cook/" + m.Date + "/" + m.Meal
}

func cookKey(m planner.CookMeal) string { return m.Date + "/" + m.Meal + "/" + m.RecipeID }

// cookFailed answers for a meal that can't be read. True: it did.
func (h *Handler) cookFailed(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, planner.ErrNoCooking), errors.Is(err, mealie.ErrNotFound):
		http.Error(w, "There is nothing to cook here: no recipe is planned for that meal.", http.StatusNotFound)
	default:
		h.Log.Error("reading a meal to cook", "err", err)
		http.Error(w, "The recipe can't be read from Mealie right now.", http.StatusBadGateway)
	}
	return true
}

// cookNext opens what is to be cooked next today.
func (h *Handler) cookNext(w http.ResponseWriter, r *http.Request, _ *session) {
	m, err := h.Planner.NextMeal(r.Context(), h.Now())
	if errors.Is(err, planner.ErrNoCooking) {
		h.redirect(w, r, "/week/"+schedule.ThisWeek(h.Now())+"?m=no-cooking", http.StatusSeeOther)
		return
	}
	if !h.cookFailed(w, err) {
		h.redirect(w, r, cookPath(m), http.StatusSeeOther)
	}
}

func (h *Handler) cook(w http.ResponseWriter, r *http.Request, s *session) {
	m, err := h.cookMeal(r)
	if h.cookFailed(w, err) {
		return
	}
	v, err := h.Planner.Cook(r.Context(), m)
	if h.cookFailed(w, err) {
		return
	}
	p := h.page(s, v.Name)
	p.Cook = &cookPage{CookView: v, Here: here(r, v.CookMeal), Back: "/", Embedded: r.PathValue("proof") != ""}
	if day, err := time.Parse(dateOnly, v.Date); err == nil {
		p.Cook.Back = "/week/" + schedule.ThisWeek(day)
	}
	p.CanChange = h.Planner.CanChange(r.Context())
	p.Error = cookProblems[r.URL.Query().Get("e")]
	if p.Cook.Warm = p.CanChange && h.Planner.Warms(); p.Cook.Warm {
		h.warm()
	}
	h.mu.Lock()
	p.Cook.Waiting = h.asking[cookKey(v.CookMeal)]
	h.mu.Unlock()
	if !p.Cook.Embedded {
		w.Header().Set("Content-Security-Policy", cookPolicy("'none'"))
	}
	h.render(w, http.StatusOK, "cook", p)
}

var cookProblems = map[string]string{
	"changed": "Another recipe is planned for this meal by now, so that wasn't done.",
	"stale":   "Not used: something else was changed since. Ask again.",
	"busy":    "One question at a time: the last answer is still on its way.",
	"save":    "It couldn't be saved to Mealie, so there is no new recipe. Trying again is safe.",
	"failed":  "That didn't work. Try again.",
}

func (h *Handler) cookDo(w http.ResponseWriter, r *http.Request, _ *session) {
	m, err := h.cookMeal(r)
	if h.cookFailed(w, err) {
		return
	}
	f, ctx := r.PostForm, r.Context()
	back := func(e string) {
		to := here(r, m)
		if e != "" {
			to += "?e=" + e
		}
		h.redirect(w, r, to, http.StatusSeeOther)
	}
	if id := f.Get("recipe"); id != "" && id != m.RecipeID {
		if m.Meal != planner.MealNow { // the plan was changed under them
			back("changed")
			return
		}
		m.RecipeID = id // the page was opened by the recipe's slug
	}
	e := "failed"
	switch f.Get("do") {
	case "ask":
		h.ask(w, r, m, back)
		return
	case "use", "decline":
		turn, terr := strconv.Atoi(f.Get("turn"))
		if terr != nil {
			turn = -1
		}
		err = h.Planner.AnswerOffer(ctx, m, turn, f.Get("do") == "use")
		if errors.Is(err, planner.ErrGone) {
			err = nil // answered already: the page shows it
		}
		if errors.Is(err, planner.ErrStale) {
			back("stale")
			return
		}
	case "undo":
		err = h.Planner.UndoSwap(ctx, m)
	case "save":
		e = "save"
		_, err = h.Planner.SaveMyVersion(ctx, m, f.Get("name"))
	case "serves":
		n, _ := strconv.Atoi(f.Get("serves"))
		err = h.Planner.SetServings(ctx, m, n)
	default:
		http.Error(w, "There is no such thing to do.", http.StatusBadRequest)
		return
	}
	if err != nil {
		h.Log.Error("cooking", "do", f.Get("do"), "err", err)
		back(e)
		return
	}
	back("")
}

// ask notes the question and has it answered; the page looks for the answer.
func (h *Handler) ask(w http.ResponseWriter, r *http.Request, m planner.CookMeal, back func(string)) {
	key := cookKey(m)
	h.mu.Lock()
	busy := h.asking[key]
	h.asking[key] = true
	h.mu.Unlock()
	if busy {
		back("busy")
		return
	}
	done := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.asking, key)
	}
	if err := h.Planner.Ask(r.Context(), m, r.PostForm.Get("text")); err != nil {
		h.Log.Error("noting a question", "err", err)
		done()
		back("failed")
		return
	}
	step, _ := strconv.Atoi(r.PostForm.Get("step"))
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		defer done()
		ctx, cancel := context.WithTimeout(h.Base, planner.CookWait+time.Minute)
		defer cancel()
		if err := h.Planner.Answer(ctx, m, step); err != nil {
			h.Log.Error("answering a question", "err", err)
		}
	}()
	back("")
}

var openable = regexp.MustCompile(`^(?:cook(?:/[\w-]+/[\w-]+)?|week/[\d-]+(?:/[\w-]+)?|recipes?(?:/[\w-]+)?)$`)

// open is where other systems link to. Coming from another site, the browser
// doesn't bring the session's cookie (SameSite=Strict), so this only passes on
// to the page, as a visit of our own.
func (h *Handler) open(w http.ResponseWriter, r *http.Request) {
	headers(w)
	to := r.PathValue("to")
	if !openable.MatchString(to) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html lang="en"><meta name="viewport" content="width=device-width"><title>meals</title><meta http-equiv="refresh" content="0;url=%[1]s"><p><a href="%[1]s">Continue</a></p></html>`, html.EscapeString(h.Prefix+"/"+to))
}
