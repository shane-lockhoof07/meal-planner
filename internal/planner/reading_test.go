package planner

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
)

// counter counts what is asked of Mealie, and how much of it at once.
type counter struct {
	mu        sync.Mutex
	asked     map[string]int
	now, peak int
	wait      time.Duration
}

func (c *counter) in(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/") {
			c.mu.Lock()
			c.asked[strings.TrimPrefix(r.URL.Path, "/api/")]++
			c.now++
			c.peak = max(c.peak, c.now)
			c.mu.Unlock()
			time.Sleep(c.wait)
			defer func() { c.mu.Lock(); c.now--; c.mu.Unlock() }()
		}
		next.ServeHTTP(w, r)
	})
}

// recipes lists how often each recipe was asked for since the last time.
func (c *counter) recipes() map[string]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]int{}
	for k, n := range c.asked {
		if id, ok := strings.CutPrefix(k, "recipes/"); ok {
			out[id] = n
		}
	}
	c.asked, c.peak = map[string]int{}, 0
	return out
}

func counted(t *testing.T) (*fixture, *home, *counter) {
	f, h := withHome(t)
	c := &counter{asked: map[string]int{}}
	srv := httptest.NewServer(c.in(h))
	t.Cleanup(srv.Close)
	f.p.Mealie = mealie.New(srv.URL)
	return f, h, c
}

func most(m map[string]int) int {
	n := 0
	for _, x := range m {
		n = max(n, x)
	}
	return n
}

func TestAfterAStartRecipesAreReadAFewAtOnce(t *testing.T) {
	f, h, c := counted(t)
	c.wait = 5 * time.Millisecond
	var wg sync.WaitGroup
	for range 3 { // a dashboard, a person and the planner itself
		wg.Go(func() {
			if _, err := f.p.View(context.Background(), testWeek); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	peak := c.peak
	if got := c.recipes(); len(got) != len(h.recipes) || most(got) != 1 {
		t.Errorf("asked for %v", got)
	}
	if peak < 2 || peak > atOnce+2 { // the other two may be reading their lists
		t.Errorf("%d at once", peak)
	}
}

func TestADashboardAsksForEachRecipeOnce(t *testing.T) {
	f, _, c := counted(t)
	draft(t, f)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	for name, do := range map[string]func() error{
		"today": func() error { _, err := f.p.Today(context.Background(), now); return err },
		"week":  func() error { _, err := f.p.Board(context.Background(), "2026-12-22", now); return err },
		"meals": func() error { _, err := f.p.Meals(context.Background(), "2026-12-20", "2026-12-26"); return err },
	} {
		if err := do(); err != nil {
			t.Fatal(name, err)
		}
		c.recipes()
		if err := do(); err != nil {
			t.Fatal(name, err)
		}
		c.mu.Lock()
		lists := c.asked["recipes"]
		c.mu.Unlock()
		if got := c.recipes(); len(got) == 0 || most(got) != 1 || lists > 1 {
			t.Errorf("%s: %d lists, and recipes %v", name, lists, got)
		}
	}
}

// Whatever shows ingredients shows them as they are in Mealie now, and the
// rules follow as soon as Mealie says that a recipe changed.
func TestAChangedRecipeIsSeenAtOnce(t *testing.T) {
	f, h, _ := counted(t)
	ctx := context.Background()
	h.next = 100
	h.entries[1] = mealie.Entry{ID: 1, Date: "2026-12-21", Type: "dinner", RecipeID: "Salmon bowls", RecipeScale: 1}
	h.entries[2] = mealie.Entry{ID: 2, Date: "2026-12-22", Type: "dinner", RecipeID: "Chickpea curry", RecipeScale: 1}
	foods := func() string {
		t.Helper()
		ms, err := f.p.Meals(ctx, "2026-12-21", "2026-12-21")
		if err != nil || len(ms) != 1 {
			t.Fatal(ms, err)
		}
		var out []string
		for _, i := range ms[0].Ingredients {
			out = append(out, i.Food)
		}
		return strings.Join(out, ", ")
	}
	view := func() WeekView {
		t.Helper()
		v, err := f.p.View(ctx, testWeek)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	fish := func(v WeekView) int {
		for _, x := range v.Targets {
			if strings.HasPrefix(x.Label, "fish") {
				return x.Have
			}
		}
		return -1
	}
	if v := view(); fish(v) != 1 || foods() != "salmon, brown rice, carrot, broccoli" {
		t.Fatal(fish(v), foods())
	}
	put := func(updated string, names ...string) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.recipes["Salmon bowls"] = dish("Salmon bowls", updated, names...)
	}
	// A food gets another name in Mealie: the recipe's own date stays.
	put("1", "salmon", "brown rice", "peanut", "broccoli")
	if foods() != "salmon, brown rice, peanut, broccoli" {
		t.Error("an old ingredient:", foods())
	}
	// The recipe is edited.
	put("2", "tofu", "brown rice", "peanut")
	if v := view(); fish(v) != 0 || foods() != "tofu, brown rice, peanut" {
		t.Error("an old recipe:", fish(v), foods())
	}
	put("3", "cod", "white rice", "carrot")
	h.mu.Lock()
	h.recipes["Chickpea curry"] = dish("Chickpea curry", "2", "chickpea", "white rice")
	h.mu.Unlock()
	if v := view(); fish(v) != 1 || !slices.ContainsFunc(v.Days[0].CookAhead, func(s string) bool { return strings.HasPrefix(s, "White rice") }) {
		t.Error("what to cook ahead:", fish(v), v.Days[0].CookAhead)
	}
}

func TestTheListFollowsWhatIsNeverBought(t *testing.T) {
	f, h, _ := counted(t)
	ctx := context.Background()
	h.entries[1] = mealie.Entry{ID: 1, Date: "2026-12-21", Type: "dinner", RecipeID: "Lentil soup", RecipeScale: 1}
	for never, want := range map[string]int{"": 3, "carrot": 2, "carrot, celery": 1} {
		st := f.p.Defaults
		st.NeverBuy = never
		if err := f.p.Store.SaveSettings(ctx, st); err != nil {
			t.Fatal(err)
		}
		if v, err := f.p.View(ctx, testWeek); err != nil || v.ToBuy != want {
			t.Errorf("without %q: %d to buy, %v", never, v.ToBuy, err)
		}
	}
}

func TestSideBySide(t *testing.T) {
	var mu sync.Mutex
	sum := 0
	list := make([]int, 50)
	for i := range list {
		list[i] = i
	}
	if err := sideBySide(context.Background(), list, func(_ context.Context, n int) error {
		mu.Lock()
		defer mu.Unlock()
		sum += n
		return nil
	}); err != nil || sum != 1225 {
		t.Error(sum, err)
	}
	bad, did := errors.New("no"), 0
	err := sideBySide(context.Background(), list, func(_ context.Context, n int) error {
		mu.Lock()
		defer mu.Unlock()
		did++
		return bad
	})
	if !errors.Is(err, bad) || did > atOnce {
		t.Error(did, err)
	}
	gone, stop := context.WithCancel(context.Background())
	stop()
	if err := sideBySide(gone, list, func(context.Context, int) error { t.Error("ran"); return nil }); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

// BenchmarkRules is what every page and every call of a dashboard does with
// 200 recipes that haven't changed.
func BenchmarkRules(b *testing.B) {
	p := &Planner{cache: map[string]cached{}}
	for i := range 200 {
		r := dish(fmt.Sprint("Dish ", i), "1", "salmon", "brown rice", "carrot", "broccoli", "soy sauce", "ginger", "garlic", "sesame oil", "lime", "cilantro")
		for range 6 {
			r.Instructions = append(r.Instructions, mealie.Step{Text: "Cook the carrot over medium heat for 5 to 10 minutes, stirring now and then, until it is soft. Set it aside while you get on with the rest."})
		}
		p.cache[r.ID] = cached{updated: "1", recipe: &r}
	}
	never := plan.Defaults().Never()
	b.ReportAllocs()
	for b.Loop() {
		for i := range 200 {
			if _, err := p.described(context.Background(), "", fmt.Sprint("Dish ", i), "1", never); err != nil {
				b.Fatal(err)
			}
		}
	}
}
