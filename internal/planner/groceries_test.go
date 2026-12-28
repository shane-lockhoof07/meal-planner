package planner

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/schedule"
	"meal-planner/internal/store"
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
	calls  int // to Vikunja
	limit  int // calls Vikunja takes before it refuses one; 0 = no limit
	left   int

	raw      bool // the recipe's ingredients are only text
	noParser bool // Mealie can't split them
}

func (l *list) vikunja(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls++
	if l.limit > 0 {
		if l.left == 0 {
			l.left = l.limit
			w.Header().Set("X-Ratelimit-Reset", fmt.Sprint(time.Now().Unix()))
			http.Error(w, "Too Many Requests", http.StatusTooManyRequests)
			return
		}
		l.left--
	}
	var id int64
	switch {
	case strings.HasSuffix(r.URL.Path, "/projects"):
		json.NewEncoder(w).Encode([]vikunja.Project{{ID: 8, Title: "Groceries"}, {ID: 9, Title: "Preview"}})
	case r.Method == http.MethodPut:
		l.writes++
		l.next++
		t := map[string]any{}
		json.NewDecoder(r.Body).Decode(&t)
		fmt.Sscanf(r.URL.Path, "/api/v1/projects/%d", &id)
		t["id"], t["project_id"], t["done"] = l.next, id, false
		l.tasks[l.next] = t
		json.NewEncoder(w).Encode(t)
	case r.URL.Path == "/api/v1/tasks":
		ids := []int64{}
		for id := range l.tasks {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		out := []any{}
		for i := (page - 1) * 50; i < min(page*50, len(ids)); i++ {
			out = append(out, l.tasks[ids[i]])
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
	if strings.HasSuffix(r.URL.Path, "/parser/ingredients") {
		if l.noParser {
			http.Error(w, "no", http.StatusInternalServerError)
			return
		}
		var in struct{ Ingredients []string }
		json.NewDecoder(r.Body).Decode(&in)
		out := []any{}
		for _, f := range in.Ingredients {
			out = append(out, map[string]any{"ingredient": mealie.Ingredient{Food: &mealie.Food{ID: f, Name: f}}})
		}
		json.NewEncoder(w).Encode(out)
		return
	}
	if !strings.HasSuffix(r.URL.Path, "/recipes/r") {
		http.Error(w, "no", http.StatusNotFound)
		return
	}
	if r.Method == http.MethodPatch {
		l.raw = false
	}
	rec := mealie.Recipe{ID: "r", Slug: "r", Name: "Soup & bread"}
	// In a fixed order, as Mealie's: a map's own changes from call to call.
	for _, f := range slices.Sorted(maps.Keys(l.foods)) {
		n := l.foods[f]
		if l.raw {
			rec.Ingredients = append(rec.Ingredients, mealie.Ingredient{Note: f})
			continue
		}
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
	for _, s := range []string{"Leeks, 2", "Leeks, 4", "My leek", "Onions, 2", "Onions, 6", "Potatoes, 2", "Milk"} {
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

// The boxes on "Check at home" can be ticked, and stay ticked when the list
// changes; the item isn't theirs because of it.
func TestTicksAtHomeStay(t *testing.T) {
	f, l := withList(t)
	l.foods = map[string]float64{"olive oil": 1, "sesame oil": 1, "salt": 1}
	run(t, f)
	home := l.task("Check at home: 2 things")
	if home == nil {
		t.Fatalf("%v", l.tasks)
	}
	html := home["description"].(string)
	home["description"] = strings.Replace(html, `data-checked="false"`, `data-checked="true"`, 1)
	l.foods["cooking spray"] = 1
	if r := run(t, f); r.Updated != 1 || r.LeftAlone != 0 {
		t.Fatalf("%+v", r)
	}
	html = l.task("Check at home: 3 things")["description"].(string)
	ticked := html[strings.Index(html, `data-checked="true"`):]
	if strings.Count(html, `data-checked="true"`) != 1 || strings.Index(ticked, "Olive oil") > strings.Index(ticked, "</li>") {
		t.Error(html)
	}
}

func TestCopyToLookAt(t *testing.T) {
	f, l := withList(t)
	ctx := context.Background()
	run(t, f)
	for _, x := range l.tasks { // all bought
		x["done"] = true
	}
	n, err := f.p.CopyGroceries(ctx, testWeek, "preview")
	if err != nil || n != 2 || len(l.tasks) != 4 {
		t.Fatal(n, err, l.tasks)
	}
	copied := 0
	for _, x := range l.tasks {
		if fmt.Sprint(x["project_id"]) == "9" && x["done"] == false && x["position"] != nil {
			copied++
		}
	}
	if copied != 2 {
		t.Error(l.tasks)
	}
	// Nothing about it is remembered.
	if r := run(t, f); r.LeftAlone != 2 || r.Created+r.Updated+r.Removed != 0 {
		t.Errorf("%+v", r)
	}
	writes := l.writes
	for _, to := range []string{"Preview", "Groceries", "Nowhere"} { // in use, their own, not there
		if _, err := f.p.CopyGroceries(ctx, testWeek, to); err == nil {
			t.Errorf("copied to %s", to)
		}
	}
	if l.writes != writes {
		t.Error("it wrote something")
	}
}

func TestListStartsAtTheFirstAisle(t *testing.T) {
	f, l := withList(t)
	l.foods = map[string]float64{"olive oil": 1, "carrot": 1, "onion": 1}
	run(t, f)
	at := func(title string) float64 { return l.task(title)["position"].(float64) }
	if !(at("Carrots, 2") < at("Onions, 2") && at("Onions, 2") < at("Check at home: 1 thing")) {
		t.Errorf("%v", l.tasks)
	}
}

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
	if r := run(t, f); r != (Result{Items: 2, Created: 2}) || l.titles() != "2: Leeks, 2 | Onions, 2" {
		t.Fatalf("%+v %s", r, l.titles())
	}
	before := l.writes
	if r := run(t, f); r != (Result{Items: 2}) || l.writes != before {
		t.Fatalf("a second run wrote something: %+v", r)
	}
	l.foods = map[string]float64{"onion": 3, "potato": 1}
	if r := run(t, f); r != (Result{Items: 2, Created: 1, Updated: 1, Removed: 1}) || l.titles() != "2: Onions, 6 | Potatoes, 2" {
		t.Fatalf("%+v %s", r, l.titles())
	}
}

func TestLeavesPeoplesChangesAlone(t *testing.T) {
	f, l := withList(t)
	l.foods["potato"] = 1
	l.tasks[500] = map[string]any{"id": 500, "title": "Milk", "project_id": 8, "done": false}
	run(t, f)
	l.task("Leeks, 2")["title"] = "My leek"              // edited
	l.task("Onions, 2")["done"] = true                   // ticked
	delete(l.tasks, l.task("Potatoes, 2")["id"].(int64)) // deleted
	l.foods = map[string]float64{"leek": 2, "onion": 3, "potato": 1}
	if r := run(t, f); r != (Result{Items: 3, LeftAlone: 3}) || l.titles() != "3: My leek | Onions, 2 | Milk" {
		t.Fatalf("%+v %s", r, l.titles())
	}
	// Nor are they removed when the plan no longer needs them.
	l.foods = nil
	if r := run(t, f); r.Removed != 0 || l.titles() != "3: My leek | Onions, 2 | Milk" {
		t.Fatalf("%+v %s", r, l.titles())
	}
}

func TestLostRecordIsNotADuplicate(t *testing.T) {
	f, l := withList(t)
	run(t, f)
	if err := f.p.Store.ForgetGroceryItem(context.Background(), testWeek, "food:leek"); err != nil {
		t.Fatal(err)
	}
	run(t, f)
	if l.titles() != "2: Leeks, 2 | Onions, 2" {
		t.Fatal(l.titles())
	}
}

// More items than Vikunja takes calls in a minute: the list still gets done,
// and running it again doesn't read every task one by one.
func TestLongListAndRateLimit(t *testing.T) {
	f, l := withList(t)
	for i := range 118 {
		l.foods[fmt.Sprintf("food %d", i)] = 1
	}
	l.limit, l.left = 70, 70
	if r := run(t, f); r != (Result{Items: 120, Created: 120}) || len(l.tasks) != 120 {
		t.Fatalf("%+v, %d tasks", r, len(l.tasks))
	}
	l.limit, l.calls = 0, 0
	if r := run(t, f); r != (Result{Items: 120}) || l.calls > 5 {
		t.Fatalf("%+v in %d calls", r, l.calls)
	}
}

func TestSplitsIngredientsFirst(t *testing.T) {
	f, l := withList(t)
	l.raw = true
	if _, _, _, err := f.p.GroceryList(context.Background(), testWeek); err != nil || !l.raw {
		t.Fatal("only showing the list changed the recipe:", err)
	}
	if run(t, f); l.raw || l.titles() != "2: Leeks, 2 | Onions, 2" {
		t.Fatalf("raw %v, %s", l.raw, l.titles())
	}
}

func TestListWithoutSplitting(t *testing.T) {
	f, l := withList(t)
	l.raw, l.noParser = true, true
	if r := run(t, f); r != (Result{Items: 2, Created: 2}) {
		t.Fatalf("%+v", r)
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

// A list from when every food of Mealie's was its own item: its tasks are
// added up too, unless someone has already been shopping with them.
func TestMergesAnOlderList(t *testing.T) {
	for _, ticked := range []bool{false, true} {
		f, l := withList(t)
		ctx := context.Background()
		l.foods = map[string]float64{"jalapeño": 1, "jalapeño pepper": 1}
		for id, food := range map[int64]string{101: "jalapeño", 102: "jalapeño pepper"} {
			l.tasks[id] = map[string]any{"id": id, "title": food + ", 2", "description": "", "project_id": 8, "done": false}
			if err := f.p.Store.SaveGroceryItem(ctx, testWeek, store.GroceryItem{Key: food, TaskID: id, Written: fingerprint(food+", 2", "")}); err != nil {
				t.Fatal(err)
			}
		}
		l.tasks[101]["done"] = ticked
		if ticked {
			if r := run(t, f); r != (Result{Items: 1, LeftAlone: 1}) || len(l.tasks) != 2 || l.writes != 0 {
				t.Fatalf("%+v %v", r, l.tasks)
			}
			continue
		}
		if r := run(t, f); r != (Result{Items: 1, Updated: 1, Removed: 1}) || len(l.tasks) != 1 || l.task("Jalapeños, 4") == nil {
			t.Fatalf("%+v %v", r, l.tasks)
		}
		before := l.writes
		if r := run(t, f); r != (Result{Items: 1}) || l.writes != before {
			t.Fatalf("a second run wrote something: %+v", r)
		}
	}
}

// A list from before "minced ginger" was known to be ginger: what was ticked
// stays ticked and isn't asked for again, and the rest becomes one item.
func TestNewWordingsKeepTheList(t *testing.T) {
	for _, ticked := range []bool{false, true} {
		f, l := withList(t)
		l.foods = map[string]float64{"minced ginger": 1}
		run(t, f)
		ctx := context.Background()
		items, err := f.p.Store.GroceryItems(ctx, testWeek)
		if err != nil || len(items) != 1 {
			t.Fatal(items, err)
		}
		// As the version before wrote it.
		g := items["food:ginger"]
		if err := f.p.Store.ForgetGroceryItem(ctx, testWeek, g.Key); err != nil {
			t.Fatal(err)
		}
		g.Key = "food:minced ginger"
		if err := f.p.Store.SaveGroceryItem(ctx, testWeek, g); err != nil {
			t.Fatal(err)
		}
		l.tasks[g.TaskID]["done"] = ticked
		r := run(t, f)
		if len(l.tasks) != 1 || r.Created != 0 || r.Removed != 0 || (r.LeftAlone == 1) != ticked {
			t.Errorf("ticked %v: %+v, %d tasks", ticked, r, len(l.tasks))
		}
	}
}
