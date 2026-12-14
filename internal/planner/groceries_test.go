package planner

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/schedule"
	"meal-planner/internal/vikunja"
)

// list is a Vikunja with one project, "Groceries", and a Mealie with one
// planned recipe whose ingredients a test can change.
type list struct {
	mu     sync.Mutex
	tasks  map[int64]map[string]any
	next   int64
	foods  map[string]float64 // produce, in pieces
	down   bool               // Mealie is down
	writes int
}

func (l *list) vikunja(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var id int64
	switch {
	case strings.HasSuffix(r.URL.Path, "/projects"):
		json.NewEncoder(w).Encode([]vikunja.Project{{ID: 8, Title: "Groceries"}})
	case r.Method == http.MethodPut:
		l.writes++
		l.next++
		t := map[string]any{}
		json.NewDecoder(r.Body).Decode(&t)
		t["id"], t["project_id"], t["done"] = l.next, 8, false
		l.tasks[l.next] = t
		json.NewEncoder(w).Encode(t)
	case r.URL.Path == "/api/v1/tasks":
		out := []any{}
		for _, t := range l.tasks {
			out = append(out, t)
		}
		json.NewEncoder(w).Encode(out)
	default:
		fmt.Sscanf(r.URL.Path, "/api/v1/tasks/%d", &id)
		t, ok := l.tasks[id]
		if !ok {
			http.Error(w, "no", http.StatusNotFound)
			return
		}
		switch r.Method {
		case http.MethodPost:
			l.writes++
			json.NewDecoder(r.Body).Decode(&t)
		case http.MethodDelete:
			l.writes++
			delete(l.tasks, id)
		}
		json.NewEncoder(w).Encode(t)
	}
}

func (l *list) mealie(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.down {
		http.Error(w, "no", http.StatusBadGateway)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/mealplans") {
		items := []mealie.Entry{
			{ID: 1, Date: "2026-12-21", Type: "lunch", Title: "Leftovers"},
			{ID: 2, Date: "2026-11-02", Type: "dinner", RecipeID: "old"}, // as if the filter were ignored
		}
		if len(l.foods) > 0 {
			items = append(items, mealie.Entry{ID: 3, Date: "2026-12-20", Type: "dinner", RecipeID: "r", RecipeScale: 2})
		}
		json.NewEncoder(w).Encode(map[string]any{"items": items, "total_pages": 1})
		return
	}
	if !strings.HasSuffix(r.URL.Path, "/recipes/r") {
		http.Error(w, "no", http.StatusNotFound)
		return
	}
	rec := mealie.Recipe{ID: "r", Name: "Soup & bread"}
	for f, n := range l.foods {
		rec.Ingredients = append(rec.Ingredients, mealie.Ingredient{Quantity: &n, Food: &mealie.Food{ID: f, Name: f}})
	}
	json.NewEncoder(w).Encode(rec)
}

func (l *list) titles() string {
	got := map[string]bool{}
	for _, t := range l.tasks {
		got[t["title"].(string)] = true
	}
	var out []string
	for _, s := range []string{"Leek, 2", "Leek, 4", "My leek", "Onion, 2", "Onion, 6", "Potato, 2", "Milk"} {
		if got[s] {
			out = append(out, s)
		}
	}
	return fmt.Sprintf("%d: %s", len(l.tasks), strings.Join(out, " | "))
}

func (l *list) task(title string) map[string]any {
	for _, t := range l.tasks {
		if t["title"] == title {
			return t
		}
	}
	return nil
}

func withList(t *testing.T) (*fixture, *list) {
	f := setup(t)
	l := &list{tasks: map[int64]map[string]any{}, foods: map[string]float64{"leek": 1, "onion": 1}}
	vk, me := httptest.NewServer(http.HandlerFunc(l.vikunja)), httptest.NewServer(http.HandlerFunc(l.mealie))
	t.Cleanup(vk.Close)
	t.Cleanup(me.Close)
	f.p.Vikunja, f.p.Mealie, f.p.GroceriesProject = vikunja.New(vk.URL), mealie.New(me.URL), "Groceries"
	f.p.GroceriesAt = schedule.Slot{Day: time.Saturday, Hour: 1}
	f.p.GroceriesNoticeAt = schedule.Slot{Day: time.Saturday, Hour: 7}
	sealed, _ := f.p.Keys.Seal(ConnectionContext("mealie"), "me")
	if err := f.p.Store.SetConnection(context.Background(), "mealie", sealed); err != nil {
		t.Fatal(err)
	}
	return f, l
}

const testWeek = "2026-12-20"

func run(t *testing.T, f *fixture) Result {
	t.Helper()
	r, err := f.p.MakeGroceries(context.Background(), testWeek)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRerunFollowsThePlan(t *testing.T) {
	f, l := withList(t)
	if r := run(t, f); r != (Result{Items: 2, Created: 2}) || l.titles() != "2: Leek, 2 | Onion, 2" {
		t.Fatalf("%+v %s", r, l.titles())
	}
	before := l.writes
	if r := run(t, f); r != (Result{Items: 2}) || l.writes != before {
		t.Fatalf("a second run wrote something: %+v", r)
	}
	l.foods = map[string]float64{"onion": 3, "potato": 1}
	if r := run(t, f); r != (Result{Items: 2, Created: 1, Updated: 1, Removed: 1}) || l.titles() != "2: Onion, 6 | Potato, 2" {
		t.Fatalf("%+v %s", r, l.titles())
	}
}

func TestLeavesPeoplesChangesAlone(t *testing.T) {
	f, l := withList(t)
	l.foods["potato"] = 1
	l.tasks[500] = map[string]any{"id": 500, "title": "Milk", "project_id": 8, "done": false}
	run(t, f)
	l.task("Leek, 2")["title"] = "My leek"             // edited
	l.task("Onion, 2")["done"] = true                  // ticked
	delete(l.tasks, l.task("Potato, 2")["id"].(int64)) // deleted
	l.foods = map[string]float64{"leek": 2, "onion": 3, "potato": 1}
	if r := run(t, f); r != (Result{Items: 3, LeftAlone: 3}) || l.titles() != "3: My leek | Onion, 2 | Milk" {
		t.Fatalf("%+v %s", r, l.titles())
	}
	// Nor are they removed when the plan no longer needs them.
	l.foods = nil
	if r := run(t, f); r.Removed != 0 || l.titles() != "3: My leek | Onion, 2 | Milk" {
		t.Fatalf("%+v %s", r, l.titles())
	}
}

func TestLostRecordIsNotADuplicate(t *testing.T) {
	f, l := withList(t)
	run(t, f)
	if err := f.p.Store.ForgetGroceryItem(context.Background(), testWeek, "leek"); err != nil {
		t.Fatal(err)
	}
	run(t, f)
	if l.titles() != "2: Leek, 2 | Onion, 2" {
		t.Fatal(l.titles())
	}
}

func saturday(h, m int) time.Time { return time.Date(2026, 12, 19, h, m, 0, 0, time.UTC) }

func TestSaturday(t *testing.T) {
	f, l := withList(t)
	ctx := context.Background()
	for _, at := range []time.Time{saturday(0, 59), saturday(1, 0), saturday(6, 59), saturday(7, 0), saturday(7, 1)} {
		if err := f.p.Tick(ctx, at); err != nil {
			t.Fatal(at, err)
		}
	}
	if len(l.tasks) != 2 || len(f.sent) != 2 {
		t.Fatalf("%d tasks, sent %v", len(l.tasks), f.sent)
	}
	if m := f.sent[0]; m.title != "The grocery list is ready" || m.body != "2 items for next week." || m.click != "https://v/projects/8" {
		t.Fatalf("%+v", m)
	}
}

func TestFailureThenSuccess(t *testing.T) {
	f, l := withList(t)
	ctx := context.Background()
	l.down = true
	if err := f.p.Tick(ctx, saturday(1, 0)); err == nil {
		t.Fatal("no error")
	}
	if err := f.p.Tick(ctx, saturday(1, 1)); err != nil {
		t.Fatal("tried again at once:", err)
	}
	f.p.Tick(ctx, saturday(7, 0))
	f.p.Tick(ctx, saturday(7, 20))
	if len(f.sent) != 2 || f.sent[0].title != "The grocery list isn't ready" {
		t.Fatalf("sent %v", f.sent)
	}
	l.down = false
	if err := f.p.Tick(ctx, saturday(8, 0)); err != nil {
		t.Fatal(err)
	}
	if len(f.sent) != 4 || f.sent[2].title != "The grocery list is ready" {
		t.Fatalf("sent %v", f.sent)
	}
}

func TestEmptyPlan(t *testing.T) {
	f, l := withList(t)
	l.foods = nil
	f.p.Tick(context.Background(), saturday(7, 0))
	if len(l.tasks) != 0 || len(f.sent) != 2 || f.sent[0].title != "No grocery list this week" {
		t.Fatalf("%v", f.sent)
	}
}
