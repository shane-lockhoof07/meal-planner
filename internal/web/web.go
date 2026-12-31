// Package web is the planner's page: the week, swapping meals, the grocery
// list, requests and settings, plus a read-only JSON summary for other
// systems such as Home Assistant.
//
// Sign-in is a password per person (argon2id), set with `meal-planner
// password`; the session is a random token in a __Host- cookie (Secure,
// HttpOnly, SameSite=Strict), stored only as its SHA-256. So signing in needs
// HTTPS. Every form carries the session's CSRF token, and a POST from another
// origin is refused. The summary takes a bearer token instead and can't
// change anything.
package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"meal-planner/internal/grocery"
	"meal-planner/internal/plan"
	"meal-planner/internal/planner"
	"meal-planner/internal/schedule"
	"meal-planner/internal/store"
)

//go:embed static/favicon.svg
var faviconSVG []byte

//go:embed static/apple-touch-icon.png
var touchIconPNG []byte

const (
	CookieName = "__Host-meals"
	// A session ends 60 days after sign-in, or after 21 days unused.
	sessionLife = 60 * 24 * time.Hour
	sessionIdle = 21 * 24 * time.Hour

	maxForm     = 64 << 10
	maxRequest  = 200 // characters
	modelWait   = 4 * time.Minute
	weeksAround = 8
	dateOnly    = "2006-01-02"
)

type Handler struct {
	Store      *store.Store
	Planner    *planner.Planner
	Log        *slog.Logger
	Version    string
	Demo       bool   // made-up data: the sign-in page shows the account
	MealieLink string // Mealie as a browser reaches it; "" = no links
	// Prefix is the path the page is served under, such as "/meal-planner"
	// behind `tailscale serve --set-path`; "" = the root. Links and
	// redirects get it; requests are taken with or without it.
	Prefix string
	Base   context.Context // ends with the service; drafts run under it
	Now    func() time.Time

	PerPerson, Global *Limiter // sign-in attempts

	mu       sync.Mutex
	drafting map[string]bool
	failed   map[string]bool
	// By week: a change being worked out, one that failed, and what was proposed.
	changing, changeFailed map[string]bool
	offers                 map[string]*offer
	// By week: versions of recipes being written, and how the last run went.
	writing        map[string]bool
	writingEnded   map[string]string
	calendarStates map[string]calendarState // sign-ins on their way through Google
	asking         map[string]bool          // by meal: a question while cooking, on its way
	wg             sync.WaitGroup
}

func New(st *store.Store, p *planner.Planner, log *slog.Logger) *Handler {
	return &Handler{Store: st, Planner: p, Log: log, Base: context.Background(), Now: time.Now,
		PerPerson: NewLimiter(5, time.Minute), Global: NewLimiter(20, 15*time.Second),
		drafting: map[string]bool{}, failed: map[string]bool{},
		changing: map[string]bool{}, changeFailed: map[string]bool{}, offers: map[string]*offer{},
		writing: map[string]bool{}, writingEnded: map[string]string{}, asking: map[string]bool{}}
}

// Strip takes the prefix off a request's path when it's there, so the page
// works both under the prefix and directly on its own port.
func (h *Handler) Strip(next http.Handler) http.Handler {
	if h.Prefix == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == h.Prefix {
			http.Redirect(w, r, h.Prefix+"/", http.StatusMovedPermanently)
			return
		}
		if rest, ok := strings.CutPrefix(r.URL.Path, h.Prefix+"/"); ok {
			r2 := r.Clone(r.Context())
			r2.URL.Path, r2.URL.RawPath = "/"+rest, ""
			next.ServeHTTP(w, r2)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// redirect sends the browser to a path of this page, under the prefix.
func (h *Handler) redirect(w http.ResponseWriter, r *http.Request, path string, code int) {
	http.Redirect(w, r, h.Prefix+path, code)
}

// Wait returns once no draft or change started from the page is running.
func (h *Handler) Wait() { h.wg.Wait() }

func (h *Handler) Register(m *http.ServeMux) {
	m.HandleFunc("GET /app.css", asset("text/css; charset=utf-8", []byte(css)))
	// No sign-in: iOS may fetch the home screen icon without the cookie.
	m.HandleFunc("GET /favicon.svg", asset("image/svg+xml", faviconSVG))
	m.HandleFunc("GET /apple-touch-icon.png", asset("image/png", touchIconPNG))
	m.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		headers(w)
		h.render(w, http.StatusOK, "login", page{Title: "Sign in"})
	})
	m.HandleFunc("POST /login", h.login)
	m.HandleFunc("POST /logout", h.auth(h.logout))
	m.HandleFunc("GET /{$}", h.auth(h.home))
	m.HandleFunc("GET /week/{week}", h.auth(h.week))
	m.HandleFunc("POST /week/{week}/draft", h.auth(h.draft))
	m.HandleFunc("POST /week/{week}/groceries", h.auth(h.groceries))
	m.HandleFunc("POST /week/{week}/ingredients", h.auth(h.ingredients))
	m.HandleFunc("POST /week/{week}/change", h.auth(h.askChange))
	m.HandleFunc("POST /week/{week}/change/answer", h.auth(h.answerChange))
	m.HandleFunc("POST /week/{week}/versions", h.auth(h.writeVersions))
	m.HandleFunc("GET /version/{id}", h.auth(h.version))
	m.HandleFunc("POST /version/{id}", h.auth(h.answerVersion))
	m.HandleFunc("GET /week/{week}/{slot}", h.auth(h.choices))
	m.HandleFunc("POST /week/{week}/{slot}", h.auth(h.swap))
	m.HandleFunc("POST /calendar", h.auth(h.calendar))
	m.HandleFunc("GET /calendar/connect", h.auth(h.connectCalendar))
	m.HandleFunc("GET /calendar/callback", h.calendarCallback)
	m.HandleFunc("GET /calendar/finish", h.auth(h.finishCalendar))
	m.HandleFunc("GET /prep/{recipe}", h.auth(h.prep))
	m.HandleFunc("POST /prep/{recipe}", h.auth(h.savePrep))
	m.HandleFunc("GET /cook.js", asset("text/javascript; charset=utf-8", cookJS))
	m.HandleFunc("GET /cook", h.auth(h.cookNext))
	m.HandleFunc("POST /cook", h.auth(h.stillCooking))
	m.HandleFunc("GET /cook/{date}/{meal}", h.auth(h.cook))
	m.HandleFunc("POST /cook/{date}/{meal}", h.auth(h.cookDo))
	m.HandleFunc("GET /cook/recipe/{recipe}", h.auth(h.cook))
	m.HandleFunc("POST /cook/recipe/{recipe}", h.auth(h.cookDo))
	m.HandleFunc("GET /open/{to...}", h.open)
	m.HandleFunc("GET /in/{until}/{proof}/cook/{date}/{meal}", h.embedded(h.cook))
	m.HandleFunc("POST /in/{until}/{proof}/cook/{date}/{meal}", h.embedded(h.cookDo))
	m.HandleFunc("POST /in/{until}/{proof}/cook/{date}/{meal}/here", h.embedded(h.stillCooking))
	m.HandleFunc("POST /in/{until}/{proof}/feedback/{date}/{meal}/{recipe}/{made}", h.feedback)
	m.HandleFunc("GET /recipes", h.auth(h.recipes))
	m.HandleFunc("POST /recipes", h.auth(h.importRecipe))
	m.HandleFunc("GET /recipe/{recipe}", h.auth(h.recipe))
	m.HandleFunc("POST /recipe/{recipe}", h.auth(h.planRecipe))
	m.HandleFunc("GET /recipe/{recipe}/edit", h.auth(h.editRecipe))
	m.HandleFunc("POST /recipe/{recipe}/edit", h.auth(h.saveRecipe))
	m.HandleFunc("GET /picture/{recipe}", h.picture)
	m.HandleFunc("POST /requests", h.auth(h.request))
	m.HandleFunc("GET /settings", h.auth(h.settings))
	m.HandleFunc("POST /settings", h.auth(h.saveSettings))
	m.HandleFunc("POST /settings/password", h.auth(h.password))
	m.HandleFunc("GET /api/today", h.today)
	m.HandleFunc("GET /api/meals", h.meals)
	m.HandleFunc("GET /api/meals/recipes", h.mealRecipes)
	m.HandleFunc("GET /api/meals/recipes/{recipe}", h.mealRecipe)
	m.HandleFunc("GET /api/week", h.boardWeek)
	m.HandleFunc("GET /api/recipe/{recipe}", h.boardRecipe)
}

func asset(kind string, b []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", kind)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "max-age=3600")
		_, _ = w.Write(b)
	}
}

// ---- signing in

type session struct {
	Person store.Person
	CSRF   string
	hash   []byte
}

type handlerFunc func(w http.ResponseWriter, r *http.Request, s *session)

// HashToken is how session and reader tokens are stored.
func HashToken(t string) []byte {
	s := sha256.Sum256([]byte(t))
	return s[:]
}

// NewToken makes a 256-bit random token.
func NewToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// auth signs the request in from its cookie, and for a POST checks the
// origin and the CSRF token.
func (h *Handler) auth(next handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		headers(w)
		var s session
		c, err := r.Cookie(CookieName)
		if err == nil && len(c.Value) == 43 {
			s.hash = HashToken(c.Value)
			s.Person, s.CSRF, err = h.Store.Session(r.Context(), s.hash, sessionIdle)
		} else {
			err = store.ErrNotFound
		}
		if errors.Is(err, store.ErrNotFound) {
			if r.Method == http.MethodGet {
				h.redirect(w, r, "/login", http.StatusSeeOther)
				return
			}
			http.Error(w, "Signed out. Sign in again.", http.StatusUnauthorized)
			return
		}
		if err != nil {
			h.Log.Error("session lookup", "err", err)
			http.Error(w, "The planner is unavailable right now.", http.StatusServiceUnavailable)
			return
		}
		if r.Method == http.MethodPost {
			if !h.ownForm(w, r, &s) {
				return
			}
		}
		next(w, r, &s)
	}
}

// ownForm reads a form, and answers when it isn't one of this page's own.
func (h *Handler) ownForm(w http.ResponseWriter, r *http.Request, s *session) bool {
	if !sameOrigin(r) {
		http.Error(w, "Refused: the form came from another site.", http.StatusForbidden)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "That form couldn't be read.", http.StatusBadRequest)
		return false
	}
	if subtle.ConstantTimeCompare([]byte(r.PostForm.Get("csrf")), []byte(s.CSRF)) != 1 {
		http.Error(w, "Refused: the form has expired. Reload the page and try again.", http.StatusForbidden)
		return false
	}
	return true
}

// sameOrigin: a browser sends Origin (or at least Referer) with a POST; if
// either is there it must be this host. SameSite=Strict and the CSRF token
// are the other two locks.
func sameOrigin(r *http.Request) bool {
	src := r.Header.Get("Origin")
	if src == "" || src == "null" {
		src = r.Header.Get("Referer")
	}
	if src == "" {
		return true
	}
	u, err := url.Parse(src)
	if err != nil {
		return false
	}
	// Behind a proxy (Tailscale Serve) the browser's host may arrive as
	// X-Forwarded-Host, which a browser can't set itself.
	return u.Host == r.Host || u.Host == r.Header.Get("X-Forwarded-Host")
}

func headers(w http.ResponseWriter) {
	hd := w.Header()
	hd.Set("Cache-Control", "no-store")
	hd.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Referrer-Policy", "same-origin")
	hd.Set("X-Frame-Options", "DENY")
}

const busySigningIn = "Too many people are signing in at once. Try again in a moment."

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	headers(w)
	if !sameOrigin(r) {
		http.Error(w, "Refused: the form came from another site.", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "That form couldn't be read.", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.PostForm.Get("username"))
	fail := func(status int, msg string) {
		h.render(w, status, "login", page{Title: "Sign in", Error: msg, Username: name})
	}
	if !h.Global.Allow(0) {
		fail(http.StatusTooManyRequests, "Too many sign-in attempts. Wait a few minutes.")
		return
	}
	p, hash, err := h.Store.PasswordHash(r.Context(), name)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		h.Log.Error("sign-in lookup", "err", err)
		fail(http.StatusServiceUnavailable, "The planner is unavailable right now.")
		return
	}
	if err == nil && !h.PerPerson.Allow(p.ID) {
		h.Log.Warn("sign-in rate limited", "person", p.ID)
		fail(http.StatusTooManyRequests, "Too many sign-in attempts. Wait a few minutes.")
		return
	}
	known := err == nil && hash != ""
	if !known {
		hash = dummyHash // same work whether or not the person exists
	}
	ok, verr := VerifyPassword(r.Context(), hash, r.PostForm.Get("password"))
	if errors.Is(verr, ErrBusy) {
		w.Header().Set("Retry-After", "5")
		fail(http.StatusServiceUnavailable, busySigningIn)
		return
	}
	if verr != nil {
		h.Log.Error("password hash unreadable", "person", p.ID)
	}
	if !known || !ok || verr != nil {
		h.Log.Info("sign-in failed", "person", p.ID)
		fail(http.StatusUnauthorized, "Wrong name or password.")
		return
	}
	token, expires := NewToken(), time.Now().Add(sessionLife)
	if err := h.Store.CreateSession(r.Context(), HashToken(token), p.ID, NewToken(), expires); err != nil {
		h.Log.Error("creating session", "err", err)
		fail(http.StatusServiceUnavailable, "The planner is unavailable right now.")
		return
	}
	h.Log.Info("signed in", "person", p.ID)
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: token, Path: "/", Expires: expires,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	h.redirect(w, r, "/", http.StatusSeeOther)
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request, s *session) {
	if err := h.Store.DeleteSession(r.Context(), s.hash); err != nil {
		h.Log.Error("signing out", "err", err)
	}
	http.SetCookie(w, &http.Cookie{Name: CookieName, Path: "/", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	h.redirect(w, r, "/login", http.StatusSeeOther)
}

// ---- the week

// home shows the week people care about now: from Thursday, the next one.
func (h *Handler) home(w http.ResponseWriter, r *http.Request, _ *session) {
	now := h.Now()
	week := schedule.ThisWeek(now)
	if now.Weekday() >= time.Thursday {
		week = schedule.Week(now)
	}
	h.redirect(w, r, "/week/"+week, http.StatusSeeOther)
}

// start checks the week in the address: a Sunday, not too far away.
func (h *Handler) start(w http.ResponseWriter, r *http.Request) (time.Time, bool) {
	d, err := time.Parse(dateOnly, r.PathValue("week"))
	this, _ := time.Parse(dateOnly, schedule.ThisWeek(h.Now()))
	if err != nil || d.Weekday() != time.Sunday || d.Before(this.AddDate(0, 0, -7*weeksAround)) || d.After(this.AddDate(0, 0, 7*weeksAround)) {
		http.Error(w, "There is no such week here.", http.StatusNotFound)
		return d, false
	}
	return d, true
}

// future: the whole week is still ahead, so it can be planned anew.
func (h *Handler) future(d time.Time) bool { return d.Format(dateOnly) > h.Now().Format(dateOnly) }

var notices = map[string]string{
	"swapped": "Changed. If the groceries are listed already, update them below.", "asked": "Added to the requests.",
	"version": "Saved as a recipe of its own, and planned. If the groceries are listed already, update them below.", "declined": "Left as it was.",
	"saved": "Saved. It counts from the next plan on. Meals that are planned already stay; the week shows which of them have something you keep out.", "password": "Password changed.",
	"calendar": "Connected. What to start ahead is in the calendar within ten minutes.", "disconnected": "Disconnected. The events stay.",
	"calendar-test": "There is a test event in the calendar, about three minutes from now.",
	"prep":          "Saved. The reminders and the calendar follow within ten minutes.",
	"busy":          "The planner is busy. Try again in a few minutes.",
	"edited":        "Saved, for good. If you changed ingredients, look over what Mealie read in them.",
	"edit-undone":   "The recipe is as it was before the last edit.",
	"imported":      "Here it is. Look over the ingredients: Mealie can misread some.",
	"no-cooking":    "There is nothing left to cook today.",
}

func (h *Handler) week(w http.ResponseWriter, r *http.Request, s *session) {
	d, ok := h.start(w, r)
	if !ok {
		return
	}
	h.showWeek(w, r, s, d, http.StatusOK, notices[r.URL.Query().Get("m")], "")
}

func (h *Handler) showWeek(w http.ResponseWriter, r *http.Request, s *session, d time.Time, status int, notice, problem string) {
	start := d.Format(dateOnly)
	p := h.page(s, "Week of "+d.Format("January 2"))
	p.Notice, p.Error, p.Week = notice, problem, start
	p.Prev, p.Next = d.AddDate(0, 0, -7).Format(dateOnly), d.AddDate(0, 0, 7).Format(dateOnly)
	p.Future, p.Today = h.future(d), h.Now().Format(dateOnly)
	h.mu.Lock()
	p.Drafting = h.drafting[start]
	if h.failed[start] && p.Error == "" && !p.Drafting {
		p.Error = "The last draft failed. Is Mealie up? The details are in the service's log."
	}
	p.Changing = h.changing[start]
	if h.changeFailed[start] && !p.Changing {
		p.ChangeError = "That couldn't be worked out. Is the model available? You can change the meals one by one."
	}
	h.mu.Unlock()
	if x := changeProblems[r.URL.Query().Get("c")]; x != "" {
		p.ChangeError = x
	}
	if p.Drafting {
		p.Refresh = 10
	}
	if p.CanChange = !h.ended(d) && h.Planner.CanChange(r.Context()); p.CanChange {
		p.Offer = h.offerFor(start)
		if p.Changing {
			p.Refresh = 5
		}
		h.mu.Lock()
		p.Writing, p.WritingEnded = h.writing[start], h.writingEnded[start]
		h.mu.Unlock()
		if p.Writing && p.Refresh == 0 {
			p.Refresh = 15
		}
	}
	v, err := h.Planner.View(r.Context(), start)
	if err != nil {
		h.Log.Error("reading the week", "err", err)
		if p.Error == "" {
			p.Error = "The week can't be read from Mealie right now."
		}
		status = http.StatusBadGateway
	} else {
		p.View = &v
	}
	h.render(w, status, "week", p)
}

func (h *Handler) draft(w http.ResponseWriter, r *http.Request, s *session) {
	d, ok := h.start(w, r)
	if !ok {
		return
	}
	if !h.future(d) {
		h.showWeek(w, r, s, d, http.StatusBadRequest, "", "That week has begun: change its meals one by one.")
		return
	}
	start := d.Format(dateOnly)
	h.mu.Lock()
	running := len(h.drafting) > 0 || len(h.changing) > 0
	if !running {
		h.drafting[start] = true
		delete(h.failed, start)
	}
	h.mu.Unlock()
	if running {
		h.redirect(w, r, "/week/"+start+"?m=busy", http.StatusSeeOther)
		return
	}
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		ctx, cancel := context.WithTimeout(h.Base, modelWait+5*time.Minute)
		defer cancel()
		_, err := h.Planner.MakePlan(ctx, start, modelWait, true)
		if err != nil {
			h.Log.Error("drafting", "err", err)
		}
		h.mu.Lock()
		delete(h.drafting, start)
		if err != nil {
			h.failed[start] = true
		}
		h.mu.Unlock()
	}()
	h.redirect(w, r, "/week/"+start, http.StatusSeeOther)
}

func (h *Handler) groceries(w http.ResponseWriter, r *http.Request, s *session) {
	d, ok := h.start(w, r)
	if !ok {
		return
	}
	res, err := h.Planner.UpdateGroceries(r.Context(), d.Format(dateOnly))
	if err != nil {
		h.Log.Error("groceries", "err", err)
		h.showWeek(w, r, s, d, http.StatusBadGateway, "", "The grocery list couldn't be updated. Trying again is safe.")
		return
	}
	msg := fmt.Sprintf("Grocery list: %d added, %d changed, %d removed.", res.Created, res.Updated, res.Removed)
	if res.LeftAlone > 0 {
		msg += fmt.Sprintf(" %d left alone, because someone changed, ticked or deleted them.", res.LeftAlone)
	}
	if res.Priced > 0 {
		msg += fmt.Sprintf(" About %s for %d of the %d items.", grocery.Dollars(res.Cents), res.Priced, res.Items)
	}
	h.showWeek(w, r, s, d, http.StatusOK, msg, "")
}

func (h *Handler) ingredients(w http.ResponseWriter, r *http.Request, s *session) {
	d, ok := h.start(w, r)
	if !ok {
		return
	}
	n, err := h.Planner.FixIngredients(r.Context(), d.Format(dateOnly))
	if err != nil {
		h.Log.Error("splitting ingredients", "err", err)
		h.showWeek(w, r, s, d, http.StatusBadGateway, "", "Mealie couldn't split the ingredients.")
		return
	}
	h.showWeek(w, r, s, d, http.StatusOK, fmt.Sprintf("Mealie split %d ingredient line(s). It can misread some, so look them over in Mealie.", n), "")
}

const bestShown = 8

func (h *Handler) choices(w http.ResponseWriter, r *http.Request, s *session) {
	d, ok := h.start(w, r)
	if !ok {
		return
	}
	i := plan.SlotIndex(r.PathValue("slot"))
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	p := h.page(s, plan.Slots[i].Name())
	p.Week, p.Slot, p.Error = d.Format(dateOnly), plan.Slots[i].Key, problems[r.URL.Query().Get("e")]
	all, now, err := h.Planner.Choices(r.Context(), p.Week, p.Slot)
	if err != nil {
		h.Log.Error("listing choices", "err", err)
		p.Error = "The recipes can't be read from Mealie right now."
		h.render(w, http.StatusBadGateway, "choices", p)
		return
	}
	n := min(bestShown, len(all))
	for n > 0 && all[n-1].KeptOut != "" {
		n-- // those come last, and never fit best
	}
	p.Best, p.Rest = all[:n], all[n:]
	if now != nil {
		p.PrepOf, p.PrepName = now.ID, now.Name
	}
	p.CanChange = !h.ended(d) && h.Planner.CanChange(r.Context())
	h.render(w, http.StatusOK, "choices", p)
}

var problems = map[string]string{"swap": "That couldn't be changed. Is the recipe still in Mealie?"}

func (h *Handler) swap(w http.ResponseWriter, r *http.Request, _ *session) {
	d, ok := h.start(w, r)
	if !ok {
		return
	}
	slot := r.PathValue("slot")
	if plan.SlotIndex(slot) < 0 {
		http.NotFound(w, r)
		return
	}
	title := strings.Join(strings.Fields(r.PostForm.Get("title")), " ")
	if x := []rune(title); len(x) > 80 {
		title = string(x[:80])
	}
	if err := h.Planner.SetMeal(r.Context(), d.Format(dateOnly), slot, r.PostForm.Get("recipe"), title); err != nil {
		h.Log.Error("changing a meal", "err", err)
		h.redirect(w, r, "/week/"+d.Format(dateOnly)+"/"+slot+"?e=swap", http.StatusSeeOther)
		return
	}
	h.redirect(w, r, "/week/"+d.Format(dateOnly)+"?m=swapped", http.StatusSeeOther)
}

func (h *Handler) request(w http.ResponseWriter, r *http.Request, s *session) {
	week, err := time.Parse(dateOnly, r.PostForm.Get("week"))
	if err != nil {
		week, _ = time.Parse(dateOnly, schedule.Week(h.Now()))
	}
	text := strings.Join(strings.Fields(r.PostForm.Get("text")), " ")
	if n := len([]rune(text)); n == 0 || n > maxRequest {
		h.showWeek(w, r, s, week, http.StatusBadRequest, "", fmt.Sprintf("A request needs 1 to %d characters.", maxRequest))
		return
	}
	if err := h.Planner.AddRequest(r.Context(), text); err != nil {
		h.Log.Error("adding a request", "err", err)
		h.showWeek(w, r, s, week, http.StatusBadGateway, "", "The request couldn't be added to Vikunja.")
		return
	}
	h.redirect(w, r, "/week/"+week.Format(dateOnly)+"?m=asked", http.StatusSeeOther)
}

// ---- settings

// settingsPage has the settings as they're saved. When those can't be read,
// there is no form: the defaults in one would look like the settings, and
// saving it would wipe the allergies.
func (h *Handler) settingsPage(r *http.Request, s *session) (page, error) {
	p := h.page(s, "Settings")
	st, rev, err := h.Planner.SettingsRev(r.Context())
	if err != nil {
		h.Log.Error("reading settings", "err", err)
		return p, err
	}
	p.show(st, rev)
	return p, nil
}

const noSettings = "The settings can't be read right now, so they can't be changed either. Nothing is lost: try again in a moment."

// foodMeans says what a word in the lists of foods is taken for.
type foodMeans struct{ Word, How, Means string }

func (p *page) show(st plan.Settings, rev string) {
	p.Settings, p.Rev = &st, rev
	for _, x := range st.FoodRules().List {
		p.Foods = append(p.Foods, foodMeans{x.Word, x.How(), x.Means()})
	}
}

func (h *Handler) settings(w http.ResponseWriter, r *http.Request, s *session) {
	status := http.StatusOK
	p, err := h.settingsPage(r, s)
	p.Notice = notices[r.URL.Query().Get("m")]
	if err != nil {
		status, p.Notice, p.Error = http.StatusServiceUnavailable, "", noSettings
	}
	if p.Calendar, err = h.Planner.CalendarStatus(r.Context()); err != nil {
		h.Log.Error("reading the calendar's status", "err", err)
	}
	if x := calendarProblems[r.URL.Query().Get("e")]; x != "" && p.Error == "" {
		p.Error = x
	}
	h.render(w, status, "settings", p)
}

func (h *Handler) saveSettings(w http.ResponseWriter, r *http.Request, s *session) {
	f := r.PostForm
	var bad error
	num := func(k string) int {
		n, err := strconv.Atoi(strings.TrimSpace(f.Get(k)))
		if err != nil {
			bad = errors.New("the numbers must be whole numbers")
		}
		return n
	}
	st := plan.Settings{Servings: num("servings"), WeeknightMin: num("weeknight_min"), ReheatMin: num("reheat_min"),
		Targets: strings.TrimSpace(f.Get("targets")), Prefer: strings.TrimSpace(f.Get("prefer")), Avoid: strings.TrimSpace(f.Get("avoid")),
		Note: strings.TrimSpace(f.Get("note")), MaxSuggestions: num("max_suggestions"), Feeds: strings.Join(strings.Fields(f.Get("feeds")), "\n"),
		NeverBuy: strings.TrimSpace(f.Get("never_buy")), FewerItems: num("fewer_items"),
		Versions: f.Get("versions") != "", Allergies: strings.TrimSpace(f.Get("allergies")), KeepOut: strings.TrimSpace(f.Get("keep_out")), PreferNot: strings.TrimSpace(f.Get("prefer_not")),
		LunchAt: strings.TrimSpace(f.Get("lunch_at")), DinnerAt: strings.TrimSpace(f.Get("dinner_at")), ShopBy: strings.TrimSpace(f.Get("shop_by"))}
	if bad == nil {
		bad = st.Check()
	}
	p := h.page(s, "Settings")
	p.show(st, f.Get("rev"))
	if bad != nil {
		p.Error = "Not saved: " + bad.Error() + "."
		h.render(w, http.StatusBadRequest, "settings", p)
		return
	}
	ok, err := h.Store.ReplaceSettings(r.Context(), st, f.Get("rev"))
	if err == nil && !ok {
		// Not with what they typed: saving that once more would undo what
		// somebody else did, an allergy they added for one.
		status := http.StatusConflict
		if p, err = h.settingsPage(r, s); err != nil {
			status, p.Error = http.StatusServiceUnavailable, "Not saved. "+noSettings
		} else {
			p.Error = "Not saved: the settings were changed since you opened this page. Below is how they are now. Make your change again."
		}
		h.render(w, status, "settings", p)
		return
	}
	if err != nil {
		h.Log.Error("saving settings", "err", err)
		p.Error = "The settings couldn't be saved right now."
		h.render(w, http.StatusServiceUnavailable, "settings", p)
		return
	}
	h.redirect(w, r, "/settings?m=saved", http.StatusSeeOther)
}

func (h *Handler) password(w http.ResponseWriter, r *http.Request, s *session) {
	fail := func(status int, msg string) {
		p, err := h.settingsPage(r, s)
		if p.Error = msg; err != nil {
			p.Error += " " + noSettings
		}
		h.render(w, status, "settings", p)
	}
	if !h.PerPerson.Allow(s.Person.ID) {
		fail(http.StatusTooManyRequests, "Too many attempts. Wait a few minutes.")
		return
	}
	_, hash, err := h.Store.PasswordHash(r.Context(), s.Person.Name)
	if err != nil {
		fail(http.StatusServiceUnavailable, "The planner is unavailable right now.")
		return
	}
	busy := func() {
		w.Header().Set("Retry-After", "5")
		fail(http.StatusServiceUnavailable, busySigningIn)
	}
	ok, err := VerifyPassword(r.Context(), hash, r.PostForm.Get("current"))
	if errors.Is(err, ErrBusy) {
		busy()
		return
	}
	if err != nil || !ok {
		fail(http.StatusForbidden, "The current password is wrong.")
		return
	}
	pw := r.PostForm.Get("new")
	if pw != r.PostForm.Get("again") {
		fail(http.StatusBadRequest, "The new passwords aren't the same.")
		return
	}
	hash, err = HashPassword(r.Context(), pw)
	if errors.Is(err, ErrBusy) {
		busy()
		return
	}
	if err != nil {
		fail(http.StatusBadRequest, "Not changed: "+err.Error()+".")
		return
	}
	// Signs out every session, this one included; then start a fresh one.
	if err := h.Store.SetPassword(r.Context(), s.Person.ID, hash); err != nil {
		h.Log.Error("changing a password", "err", err)
		fail(http.StatusServiceUnavailable, "The planner is unavailable right now.")
		return
	}
	token, expires := NewToken(), time.Now().Add(sessionLife)
	if err := h.Store.CreateSession(r.Context(), HashToken(token), s.Person.ID, NewToken(), expires); err != nil {
		h.redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: token, Path: "/", Expires: expires,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	h.redirect(w, r, "/settings?m=password", http.StatusSeeOther)
}

// ---- for other systems

// reader lets a request with a read-only token through, and answers any other.
func (h *Handler) reader(w http.ResponseWriter, r *http.Request) bool {
	headers(w)
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(token) != 43 {
		http.Error(w, "a token is needed", http.StatusUnauthorized)
		return false
	}
	known, err := h.Store.ReaderKnown(r.Context(), HashToken(token))
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return false
	}
	if !known {
		http.Error(w, "unknown token", http.StatusUnauthorized)
	}
	return known
}

// meals is the planned lunches and dinners with their ingredients, for a food
// diary.
func (h *Handler) meals(w http.ResponseWriter, r *http.Request) {
	if !h.reader(w, r) {
		return
	}
	out, err := h.Planner.Meals(r.Context(), r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if errors.Is(err, planner.ErrDays) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		h.Log.Error("meals", "err", err)
		http.Error(w, "unavailable", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"meals": out})
}

// mealRecipes is every recipe by name, and mealRecipe one with its ingredients,
// for a food diary to log what was not planned.
func (h *Handler) mealRecipes(w http.ResponseWriter, r *http.Request) {
	if !h.reader(w, r) {
		return
	}
	out, err := h.Planner.FeedRecipes(r.Context())
	h.board(w, map[string]any{"recipes": out}, err)
}

func (h *Handler) mealRecipe(w http.ResponseWriter, r *http.Request) {
	if !h.reader(w, r) {
		return
	}
	out, err := h.Planner.FeedRecipe(r.Context(), r.PathValue("recipe"))
	h.board(w, out, err)
}

func (h *Handler) today(w http.ResponseWriter, r *http.Request) {
	if !h.reader(w, r) {
		return
	}
	t, err := h.Planner.Today(r.Context(), h.Now())
	if err != nil {
		h.Log.Error("summary", "err", err)
		http.Error(w, "unavailable", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(t)
}
