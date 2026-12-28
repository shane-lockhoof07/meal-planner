package planner

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
)

type obj = map[string]any

// answering is a model that says the beef and the onion make the dish, and
// whose versions come from write.
func answering(write func(prompt string) string) func(string) string {
	return func(prompt string) string {
		if strings.Contains(prompt, "make it taste like itself") {
			return `{"flavours": [{"line": 1, "what": "browned beef"}, {"line": 2, "what": "sweet onion"}, {"line": 40, "what": "made up"}]}`
		}
		return write(prompt)
	}
}

func lineOf(n int, q float64, unit, food string) obj {
	return obj{"line": n, "quantity": q, "unit": unit, "food": food, "note": "", "premade": false}
}

// simplerStew is a good answer for the stew below: turnip out, potato in.
func simplerStew() obj {
	return obj{"worth_it": true, "minutes": 40,
		"flavours":    []obj{{"taste": "browned beef", "ingredient": "beef"}, {"taste": "sweet onion", "ingredient": "onion"}},
		"ingredients": []obj{lineOf(1, 1, "", "beef"), lineOf(2, 2, "", "onion"), lineOf(0, 2, "", "potato"), lineOf(5, 1, "", "carrot")},
		"steps":       []string{"Brown the beef with the onion.", "Add the potato and carrot and simmer until tender."},
		"changes":     []obj{{"from": "turnip", "to": "potato", "why": "The roast needs potatoes too."}, {"from": "saffron", "to": "nothing", "why": "Nobody would taste it."}}}
}

func stew() mealie.Recipe {
	r := dish("Beef stew", "1", "beef", "onion", "turnip", "saffron", "carrot")
	r.TotalTime = "60 minutes"
	r.Instructions = []mealie.Step{{Text: "Brown the beef with the onion."}, {Text: "Add turnip, saffron and carrot, and simmer."}}
	return r
}

func TestVersionChecks(t *testing.T) {
	st := plan.Defaults()
	st.KeepOut, st.Avoid = "mushroom", "processed_meat"
	job := versionJob{kind: Simpler, recipe: stew(), settings: st, week: []plan.Buy{{Food: "food:potato"}, {Food: "food:carrot"}},
		keep: []keepLine{{1, "beef"}, {2, "onion"}}}
	for name, c := range map[string]struct {
		change func(obj)
		kind   string
		want   string // "" = fine
	}{
		"good": {func(obj) {}, Simpler, ""},
		"steps use what's gone": {func(o obj) { o["steps"] = []string{"Brown the beef with the onion.", "Add potato, turnip and carrot."} },
			Simpler, "the steps still use turnip"},
		"steps forget a new one": {func(o obj) { o["steps"] = []string{"Brown the beef with the onion.", "Simmer with the carrot."} },
			Simpler, "what to do with the potato"},
		"a lost flavour": {func(o obj) {
			o["flavours"] = []obj{{"taste": "beef", "ingredient": "beef"}, {"taste": "saffron", "ingredient": "saffron"}}
		}, Premade, "which isn't in your ingredients"},
		"what makes the dish": {func(o obj) {
			o["ingredients"].([]obj)[1] = lineOf(0, 1, "", "leek")
			o["steps"] = []string{"Brown the beef with the leek.", "Add the potato and carrot."}
			o["flavours"] = []obj{{"taste": "a", "ingredient": "beef"}, {"taste": "b", "ingredient": "leek"}}
		}, Simpler, "line 2, onion, makes this dish"},
		"twice": {func(o obj) {
			o["ingredients"] = append(o["ingredients"].([]obj), lineOf(0, 1, "", "potatoes"))
		}, Simpler, "2 times"},
		"another protein": {func(o obj) {
			o["ingredients"].([]obj)[0] = lineOf(0, 1, "", "tofu")
			o["steps"] = []string{"Brown the tofu with the onion.", "Add the potato and carrot."}
			o["flavours"] = []obj{{"taste": "a", "ingredient": "tofu"}, {"taste": "b", "ingredient": "onion"}}
		}, Simpler, "the main protein must stay beef"},
		"kept out": {func(o obj) {
			o["ingredients"] = append(o["ingredients"].([]obj), lineOf(0, 1, "", "mushrooms"))
			o["steps"] = []string{"Brown the beef with the onion and mushrooms.", "Add the potato and carrot."}
		}, Simpler, "which the household keeps out"},
		"avoided": {func(o obj) {
			o["ingredients"] = append(o["ingredients"].([]obj), lineOf(0, 1, "", "bacon"))
			o["steps"] = []string{"Brown the beef with the onion and bacon.", "Add the potato and carrot."}
		}, Simpler, "it now has processed meat"},
		"more to buy": {func(o obj) {
			o["ingredients"] = []obj{lineOf(1, 1, "", "beef"), lineOf(2, 1, "", "onion"), lineOf(3, 1, "", "turnip"), lineOf(5, 1, "", "carrot"),
				lineOf(0, 1, "", "fennel"), lineOf(0, 1, "", "parsnip")}
			o["steps"] = []string{"Brown the beef with the onion.", "Add the turnip, carrot, fennel and parsnip."}
		}, Simpler, "adds more things to buy"},
		"nothing changed": {func(o obj) {
			o["ingredients"] = []obj{lineOf(1, 1, "", "beef"), lineOf(2, 1, "", "onion"), lineOf(3, 1, "", "turnip"), lineOf(4, 1, "", "saffron"), lineOf(5, 1, "", "carrot")}
		}, Simpler, "nothing was replaced"},
		"its own names for the flavours": {func(o obj) { o["flavours"] = []obj{{"taste": "beefy", "ingredient": "boeuf"}} }, Simpler, ""},
		"nothing ready-made":             {func(obj) {}, Premade, "set premade to true"},
	} {
		x := simplerStew()
		c.change(x)
		b, _ := json.Marshal(x)
		var r rewriteReply
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		j := job
		j.kind = c.kind
		got := strings.Join(j.check(j.read(r)), "; ")
		if c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// A line that claims to be the recipe's own but names another food is a new
// one: it mustn't end up as the old food in Mealie.
func TestVersionLinesAreWhatTheySay(t *testing.T) {
	job := versionJob{kind: Simpler, recipe: stew(), settings: plan.Defaults()}
	x := simplerStew()
	x["steps"] = []string{"1. Brown the beef.", "2 onions go in next."}
	x["ingredients"] = []obj{lineOf(1, 1, "", "Beef"), lineOf(3, 2, "", "potato"), lineOf(2, 1, "cup", "onion"), lineOf(99, 1, "", "leek")}
	b, _ := json.Marshal(x)
	var r rewriteReply
	json.Unmarshal(b, &r)
	var from []int
	for _, l := range job.read(r).Lines {
		from = append(from, l.From)
	}
	if !slices.Equal(from, []int{0, -1, -1, -1}) {
		t.Error(from)
	}
	if got := job.read(r).Steps; !slices.Equal(got, []string{"Brown the beef.", "2 onions go in next."}) {
		t.Error(got)
	}
}

func versioning(t *testing.T) (*fixture, *home) {
	f, h := withHome(t)
	f.connect(t, "model-hub")
	h.recipes["Beef stew"] = stew()
	h.planWeek("Roast chicken", "Beef stew")
	h.model = answering(func(string) string { b, _ := json.Marshal(simplerStew()); return string(b) })
	return f, h
}

func TestAVersionIsMadeOnlyWhenAccepted(t *testing.T) {
	f, h := versioning(t)
	ctx := context.Background()
	n, err := f.p.MakeVersions(ctx, aWeek, "mon-dinner", Simpler)
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if !strings.Contains(h.prompt, "potato") || !strings.Contains(h.prompt, "turnip [only this recipe needs it]") {
		t.Errorf("the model isn't told about the week: %s", h.prompt)
	}
	all, _ := f.p.Store.Versions(ctx)
	id := all[0].ID
	count, was := len(h.recipes), h.recipes["Beef stew"]
	x, err := f.p.Version(ctx, id)
	if err != nil || x.Stale || x.Fewer != 2 || x.Meal != "Monday dinner" || len(x.Before) != 5 || len(x.After) != 4 {
		t.Fatalf("%+v %v", x, err)
	}
	if len(h.recipes) != count {
		t.Fatal("a recipe was made before anybody agreed")
	}
	v, _ := f.p.View(ctx, aWeek)
	if v.Offered != 1 || len(v.Days[1].Dinner.Versions) != 1 {
		t.Errorf("not on the page: %+v", v.Days[1].Dinner)
	}

	if err := f.p.AcceptVersion(ctx, id, before); err != nil {
		t.Fatal(err)
	}
	if err := f.p.AcceptVersion(ctx, id, before); !errors.Is(err, ErrGone) {
		t.Errorf("accepted twice: %v", err)
	}
	made := h.recipes["Beef stew (simpler)"]
	if len(made.Ingredients) != 4 || made.Ingredients[2].Food.Name != "potato" || *made.Ingredients[1].Quantity != 2 || len(made.Instructions) != 2 {
		t.Errorf("%+v", made)
	}
	if now := h.recipes["Beef stew"]; len(now.Ingredients) != len(was.Ingredients) || now.Ingredients[2].Food.Name != "turnip" || now.Instructions[1] != was.Instructions[1] {
		t.Errorf("the original changed: %+v", now)
	}
	v, _ = f.p.View(ctx, aWeek)
	if d := v.Days[1].Dinner; d.Name != "Beef stew (simpler)" || !d.Changed || v.Offered != 0 {
		t.Errorf("%+v", d)
	}
	// The amount somebody set on the meal stays.
	for _, e := range h.entries {
		if e.RecipeID == made.ID && e.RecipeScale != 1.5 {
			t.Errorf("scale %v", e.RecipeScale)
		}
	}
	// The same dish: the original is a repeat now, and there's no version of a version.
	w, err := f.p.readWeek(ctx, "2026-12-27")
	if err != nil {
		t.Fatal(err)
	}
	if r := w.recipes[w.byID["Beef stew"]]; r.DaysAgo != 6 {
		t.Errorf("the original was eaten %d days ago", r.DaysAgo)
	}
	if n, err := f.p.MakeVersions(ctx, aWeek, "mon-dinner", Simpler); n != 0 || err != nil {
		t.Error(n, err)
	}
}

func TestVersionIsAllOrNothing(t *testing.T) {
	f, h := versioning(t)
	ctx := context.Background()
	if _, err := f.p.MakeVersions(ctx, aWeek, "mon-dinner", Simpler); err != nil {
		t.Fatal(err)
	}
	all, _ := f.p.Store.Versions(ctx)
	id, count := all[0].ID, len(h.recipes)
	left := func(when string) {
		t.Helper()
		if len(h.recipes) != count {
			t.Errorf("%s: a recipe was left behind", when)
		}
		if c, _ := f.p.Store.RecipeCopies(ctx); len(c) != 0 {
			t.Errorf("%s: %v", when, c)
		}
		if v, _ := f.p.Store.Version(ctx, id); v.State != "offered" {
			t.Errorf("%s: it can't be tried again: %s", when, v.State)
		}
		if v, _ := f.p.View(ctx, aWeek); v.Days[1].Dinner.Name != "Beef stew" {
			t.Errorf("%s: %+v", when, v.Days[1].Dinner)
		}
	}
	h.failPatch = true
	if err := f.p.AcceptVersion(ctx, id, before); err == nil {
		t.Fatal("no error")
	}
	left("the recipe can't be saved")
	h.failPatch, h.failAt = false, h.writes+1
	if err := f.p.AcceptVersion(ctx, id, before); err == nil {
		t.Fatal("no error")
	}
	left("the plan can't be saved")

	if err := f.p.AcceptVersion(ctx, id, "2026-12-23"); !errors.Is(err, ErrPast) {
		t.Errorf("a past meal: %v", err)
	}
	r := h.recipes["Beef stew"]
	r.UpdatedAt = "2"
	h.recipes["Beef stew"] = r
	if err := f.p.AcceptVersion(ctx, id, before); !errors.Is(err, ErrStale) {
		t.Errorf("a changed recipe: %v", err)
	}
	left("refused")
}

func TestVersionsAreNotAskedForTwice(t *testing.T) {
	f, h := versioning(t)
	ctx := context.Background()
	asked := 0
	h.model = answering(func(string) string {
		asked++
		return `{"worth_it": false, "flavours": [], "ingredients": [], "steps": [], "changes": [], "minutes": 0}`
	})
	for range 2 {
		if n, err := f.p.MakeVersions(ctx, aWeek, "", ""); n != 0 || err != nil {
			t.Fatal(n, err)
		}
	}
	if asked != 2 { // simpler and premade, for the one recipe with steps
		t.Errorf("asked %d times", asked)
	}
}

func TestABadVersionIsCorrectedOrDropped(t *testing.T) {
	f, h := versioning(t)
	ctx := context.Background()
	bad := simplerStew()
	bad["steps"] = []string{"Brown the beef with the onion.", "Add the potato, turnip and carrot."}
	asked := 0
	h.model = answering(func(prompt string) string {
		if asked++; asked > 1 {
			if !strings.Contains(prompt, "the steps still use turnip") {
				t.Error("the model isn't told what's wrong")
			}
			b, _ := json.Marshal(simplerStew())
			return string(b)
		}
		b, _ := json.Marshal(bad)
		return string(b)
	})
	if n, err := f.p.MakeVersions(ctx, aWeek, "mon-dinner", Simpler); n != 1 || err != nil || asked != 2 {
		t.Fatal(n, err, asked)
	}
	h.model = answering(func(string) string { b, _ := json.Marshal(bad); return string(b) })
	if n, err := f.p.MakeVersions(ctx, aWeek, "mon-dinner", Simpler); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	if v, _ := f.p.View(ctx, aWeek); v.Offered != 0 {
		t.Error("a version that breaks the rules is offered")
	}
}

func TestVersionsInTheNight(t *testing.T) {
	f, h := versioning(t)
	ctx := context.Background()
	f.p.Defaults = plan.Defaults()
	at := time.Date(2026, 12, 18, 0, 30, 0, 0, time.UTC)
	if err := f.p.versions(ctx, at); err != nil {
		t.Fatal(err)
	}
	if all, _ := f.p.Store.Versions(ctx); len(all) != 0 {
		t.Fatal("written before there was a draft")
	}
	if err := f.p.Store.FinishRun(ctx, "plan", aWeek, 2); err != nil {
		t.Fatal(err)
	}
	h.model = nil
	if err := f.p.versions(ctx, at); err != nil { // model-hub is down: said in the log, nothing else
		t.Log(err)
	}
	if err := f.p.draftNotice(ctx, time.Date(2026, 12, 18, 7, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if len(f.sent) == 0 || strings.Contains(f.sent[0].body, "versions") {
		t.Fatalf("%v", f.sent)
	}
}

func TestNewIngredientsHaveRealMeasures(t *testing.T) {
	r := Rewrite{Lines: []VersionLine{{From: -1, Quantity: 2, Unit: "cups", Food: "rice"}, {From: -1, Quantity: 1, Unit: "jar", Food: "salsa"}, {From: -1, Quantity: 1, Unit: "tbsp", Food: "honey"}}}.asRecipe(stew())
	if u := r.Ingredients[0].Unit; u.StandardUnit != "cup" || u.StandardQuantity != 1 {
		t.Errorf("%+v", u)
	}
	if u := r.Ingredients[2].Unit; u.StandardUnit != "fluid_ounce" || u.StandardQuantity != 0.5 {
		t.Errorf("%+v", u)
	}
	if u := r.Ingredients[1].Unit; u.StandardUnit != "" {
		t.Errorf("%+v", u)
	}
}

func TestFlavoursTheWrongWayRound(t *testing.T) {
	job := versionJob{kind: Premade, recipe: stew(), settings: plan.Defaults()}
	x := simplerStew()
	x["flavours"] = []obj{{"taste": "beef", "ingredient": "browned meat"}}
	b, _ := json.Marshal(x)
	var r rewriteReply
	json.Unmarshal(b, &r)
	if got := job.read(r).Flavours; len(got) != 1 || got[0] != (Flavour{"browned meat", "beef"}) {
		t.Error(got)
	}
}
