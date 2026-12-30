package planner

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
)

// The week of Sunday 20 December. Fritters soak for 18 hours and are chilled
// for one, and take 25 minutes: for lunch at 12:00 that is Saturday 16:35.
func soaking(t *testing.T) (*fixture, *home) {
	f, h := withHome(t)
	f.p.Defaults.LunchAt, f.p.Defaults.DinnerAt, f.p.Defaults.ShopBy = "12:00", "18:00", "12:00"
	r := dish("Fritters", "1", "chickpea", "parsley")
	r.Instructions = []mealie.Step{{Text: "Soak the chickpeas for 18 hours."}, {Text: "Blend, then refrigerate for 1 hour."}, {Text: "Fry."}}
	h.recipes["Fritters"] = r
	h.next = 100
	h.entries[1] = mealie.Entry{ID: 1, Date: "2026-12-20", Type: "lunch", RecipeID: "Fritters", RecipeScale: 1}
	return f, h
}

func dec(day, h, m int) time.Time { return time.Date(2026, 12, day, h, m, 0, 0, time.UTC) }

func TestPrepNotices(t *testing.T) {
	f, h := soaking(t)
	ctx := context.Background()
	tick := func(at time.Time, want int) {
		t.Helper()
		if err := f.p.TickPrep(ctx, at); err != nil {
			t.Fatal(err)
		}
		if len(f.sent) != want {
			t.Fatalf("%s: %d sent, not %d: %v", at, len(f.sent), want, f.sent)
		}
	}
	tick(dec(19, 16, 34), 0)
	tick(dec(19, 16, 35), 2) // both people
	tick(dec(19, 16, 36), 2)
	f.p.prepSaid, f.p.prepRead = nil, time.Time{} // a restart
	tick(dec(19, 16, 37), 2)
	m := f.sent[0]
	if m.click != "https://meals/week/2026-12-20" || !strings.Contains(m.body, "Sunday lunch") {
		t.Errorf("%+v", m)
	}
	for _, secret := range []string{"ritter", "hickpea", "oak"} {
		if strings.Contains(m.title+m.body, secret) {
			t.Errorf("the notice names it: %+v", m)
		}
	}
	// Swapped out a minute before: nothing to say any more.
	tick(dec(20, 10, 34), 2)
	e := h.entries[1]
	e.RecipeID = "Omelette"
	h.entries[1] = e
	tick(dec(20, 10, 35), 2)
}

func TestPrepNoticeTooLate(t *testing.T) {
	f, _ := soaking(t)
	if err := f.p.TickPrep(context.Background(), dec(19, 19, 0)); err != nil || len(f.sent) != 0 {
		t.Fatal(err, f.sent)
	}
}

func TestGroceriesNoticeSaysWhenToShop(t *testing.T) {
	f, _ := soaking(t)
	tasks, err := f.p.weekPreps(context.Background(), testWeek, time.UTC)
	if err != nil || len(tasks) != 2 {
		t.Fatal(tasks, err)
	}
	if x := shopBefore(tasks, testWeek); x == nil || x.When() != "Sat 4:35 PM" {
		t.Errorf("%+v", x)
	}
	if x := shopBefore(tasks[1:], testWeek); x != nil {
		t.Errorf("%+v", x)
	}
}

// calendar is a Google Calendar in memory.
type calendar struct {
	mu     sync.Mutex
	events map[string]map[string]any
	writes int
	made   int  // calendars
	gone   bool // the calendar was deleted
	out    bool // Google signed us out
}

func withCalendar(t *testing.T, f *fixture) *calendar {
	c := &calendar{events: map[string]map[string]any{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if r.URL.Path == "/token" {
			if c.out {
				http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
				return
			}
			w.Write([]byte(`{"access_token":"tok","refresh_token":"r","expires_in":3600,"scope":"https://www.googleapis.com/auth/calendar.app.created"}`))
			return
		}
		id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		if r.Method != http.MethodGet {
			c.writes++
		}
		switch {
		case id == "calendars":
			c.made, c.gone, c.events = c.made+1, false, map[string]map[string]any{}
			w.Write([]byte(`{"id":"cal"}`))
		case c.gone:
			http.Error(w, "no", http.StatusNotFound)
		case r.Method == http.MethodGet && id == "events":
			w.Write([]byte(`{}`))
		case r.Method == http.MethodPost && c.events[in["id"].(string)] != nil:
			http.Error(w, "exists", http.StatusConflict)
		case r.Method == http.MethodPost:
			c.events[in["id"].(string)] = in
		case c.events[id] == nil:
			http.Error(w, "no", http.StatusNotFound)
		case r.Method == http.MethodPut:
			c.events[id] = in
		case r.Method == http.MethodDelete:
			c.events[id]["status"] = "cancelled" // Google keeps the id
		default:
			json.NewEncoder(w).Encode(c.events[id])
		}
	}))
	t.Cleanup(srv.Close)
	f.p.GoogleURL = srv.URL
	ctx := context.Background()
	if err := f.p.SetGoogleApp(ctx, "id", "secret"); err != nil {
		t.Fatal(err)
	}
	if err := f.p.ConnectCalendar(ctx, "code", "a"); err != nil {
		t.Fatal(err)
	}
	return c
}

func (c *calendar) list() string {
	var out []string
	for _, what := range []string{"Soak the chickpeas for 18 hours", "Blend, then refrigerate for 1 hour", "Mine"} {
		for _, e := range c.events {
			if e["summary"] == what && e["status"] != "cancelled" {
				out = append(out, what[:4]+" "+e["start"].(map[string]any)["dateTime"].(string)[5:16])
			}
		}
	}
	return strings.Join(out, ", ")
}

func TestPrepInTheCalendar(t *testing.T) {
	f, h := soaking(t)
	c := withCalendar(t, f)
	ctx := context.Background()
	at := dec(18, 9, 0)
	tick := func(want string) {
		t.Helper()
		at = at.Add(prepRefresh)
		if err := f.p.TickPrep(ctx, at); err != nil {
			t.Fatal(err)
		}
		if got := c.list(); got != want {
			t.Fatalf("%q, not %q", got, want)
		}
	}
	set := func(id, date string) {
		h.entries[1] = mealie.Entry{ID: 1, Date: date, Type: "lunch", RecipeID: id, RecipeScale: 1}
	}
	both := "Soak 12-19T16:35, Blen 12-20T10:35"
	tick(both)
	was := c.writes
	tick(both)
	if c.writes != was {
		t.Error("written again with nothing changed")
	}
	set("Omelette", "2026-12-20")
	tick("")
	set("Fritters", "2026-12-20")
	tick(both)
	set("Fritters", "2026-12-26")
	tick("Soak 12-25T16:35, Blen 12-26T10:35")
	set("Fritters", "2026-12-20")
	tick(both)

	// One that somebody changed, and one that somebody deleted, are theirs.
	for _, e := range c.events {
		if e["summary"] == "Blend, then refrigerate for 1 hour" && e["status"] != "cancelled" {
			e["status"] = "cancelled"
		} else if e["status"] != "cancelled" {
			e["summary"] = "Mine"
		}
	}
	if err := f.p.SetRecipePrep(ctx, "Fritters", []plan.Prep{{What: "Soak", Wait: 20 * 60}, {What: "Chill", Wait: 90}}); err != nil {
		t.Fatal(err)
	}
	tick("Mine 12-19T16:35")
	set("Omelette", "2026-12-20")
	tick("Mine 12-19T16:35")
}

func TestTheCalendarGoesAway(t *testing.T) {
	f, _ := soaking(t)
	c := withCalendar(t, f)
	ctx := context.Background()
	at := dec(18, 9, 0)
	both := "Soak 12-19T16:35, Blen 12-20T10:35"
	tick := func(made int, want string) {
		t.Helper()
		at = at.Add(prepRefresh)
		if err := f.p.TickPrep(ctx, at); err != nil {
			t.Fatal(err)
		}
		if c.made != made || c.list() != want {
			t.Fatalf("%d calendars, %q", c.made, c.list())
		}
	}
	tick(1, both)
	c.gone = true // deleted in Google: a new one, with everything in it
	tick(2, both)
	c.out = true
	tick(2, both)
	if v, err := f.p.CalendarStatus(ctx); err != nil || !v.SignedOut || !v.Offered {
		t.Fatal(v, err)
	}
	c.out = false
	if err := f.p.ConnectCalendar(ctx, "code", "b"); err != nil {
		t.Fatal(err)
	}
	tick(2, both) // the same calendar again
	if err := f.p.DisconnectCalendar(ctx); err != nil {
		t.Fatal(err)
	}
	was := c.writes
	tick(2, both)
	if v, _ := f.p.CalendarStatus(ctx); v.Connected || c.writes != was {
		t.Error("still used")
	}
}

func TestThePastStaysOutOfTheCalendar(t *testing.T) {
	f, _ := soaking(t)
	c := withCalendar(t, f)
	if err := f.p.TickPrep(context.Background(), dec(19, 21, 0)); err != nil || c.list() != "Blen 12-20T10:35" {
		t.Fatal(err, c.list())
	}
}

func TestTheModelReadsRecipes(t *testing.T) {
	f, h := soaking(t)
	f.connect(t, "model-hub")
	ctx := context.Background()
	asked := 0
	h.model = func(string) string {
		asked++
		return `{"preps": [{"what": "Soak the dried chickpeas.", "minutes": 1080, "step": 1}, {"what": "Fly", "minutes": 600, "step": 9}, {"what": "Fry", "minutes": 5, "step": 3}]}`
	}
	if err := f.p.readPrep(ctx, dec(18, 12, 0)); err != nil || asked != 0 {
		t.Fatal("read by day", err)
	}
	for m := range 3 {
		if err := f.p.readPrep(ctx, dec(18, 2, m)); err != nil {
			t.Fatal(err)
		}
	}
	if asked != 1 { // the only one with steps
		t.Fatalf("asked %d times", asked)
	}
	v, err := f.p.RecipePrep(ctx, "Fritters")
	// The rules' chilling stays, though the model missed it.
	if err != nil || v.By != "model" || len(v.List) != 2 || v.List[0].What != "Soak the dried chickpeas" || v.List[1].Wait != 60 {
		t.Fatalf("%+v %v", v, err)
	}
	// A person's word is the last, also when the recipe changes.
	if err := f.p.SetRecipePrep(ctx, "Fritters", []plan.Prep{}); err != nil {
		t.Fatal(err)
	}
	r := h.recipes["Fritters"]
	r.UpdatedAt = "2"
	h.recipes["Fritters"] = r
	if err := f.p.readPrep(ctx, dec(18, 4, 0)); err != nil || asked != 1 {
		t.Fatal(asked, err)
	}
	if tasks, err := f.p.weekPreps(ctx, testWeek, time.UTC); err != nil || len(tasks) != 0 {
		t.Fatal(tasks, err)
	}
	if err := f.p.SetRecipePrep(ctx, "Fritters", nil); err != nil {
		t.Fatal(err)
	}
	if v, _ := f.p.RecipePrep(ctx, "Fritters"); v.By != "rules" || len(v.List) != 2 {
		t.Errorf("%+v", v)
	}
}
