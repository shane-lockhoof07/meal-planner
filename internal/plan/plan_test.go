package plan

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"meal-planner/internal/mealie"
)

func foods(names ...string) (out []mealie.Ingredient) {
	for _, n := range names {
		out = append(out, mealie.Ingredient{Food: &mealie.Food{ID: n, Name: n}})
	}
	return out
}

func TestDescribe(t *testing.T) {
	for name, c := range map[string]struct {
		foods          []string
		want, not      string
		protein, grain string
	}{
		"salmon bowl":  {[]string{"salmon", "brown rice", "broccoli", "carrot", "soy sauce"}, "fish oily_fish whole_grain vegetables", "legumes refined_grain", "salmon", "rice"},
		"stir fry":     {[]string{"chicken breast", "fish sauce", "green bean", "jasmine rice"}, "poultry refined_grain", "fish legumes", "chicken", "rice"},
		"soup":         {[]string{"chicken broth", "lentil", "celery", "carrot"}, "legumes vegetables", "poultry", "lentils", ""},
		"chili":        {[]string{"ground beef", "kidney bean", "beef broth"}, "red_meat legumes", "poultry", "beef", ""},
		"egg noodles":  {[]string{"egg noodle", "tofu"}, "legumes refined_grain", "", "tofu", "noodles"},
		"rice vinegar": {[]string{"rice wine vinegar", "shrimp"}, "fish", "whole_grain", "shellfish", ""},
		"bacon":        {[]string{"bacon", "potato"}, "processed_meat", "red_meat", "sausage", "potatoes"},
	} {
		r := Describe(mealie.Recipe{Name: name, Ingredients: foods(c.foods...)})
		for _, f := range strings.Fields(c.want) {
			if !r.Features[f] {
				t.Errorf("%s: no %s in %v", name, f, r.Features)
			}
		}
		for _, f := range strings.Fields(c.not) {
			if r.Features[f] {
				t.Errorf("%s: has %s", name, f)
			}
		}
		if r.Protein != c.protein || r.Grain != c.grain {
			t.Errorf("%s: %q %q", name, r.Protein, r.Grain)
		}
	}
}

func TestMinutesAndMains(t *testing.T) {
	if n := minutes(mealie.Recipe{TotalTime: "1 hour 10 minutes"}); n != 70 {
		t.Error(n)
	}
	if n := minutes(mealie.Recipe{PrepTime: "10 min", PerformTime: "25 Minutes"}); n != 35 {
		t.Error(n)
	}
	for label, want := range map[string]bool{"": true, "Dessert": false, "Side Dish": false, "Main Course": true, "Soup": true} {
		r := Describe(mealie.Recipe{Name: "x", Categories: []mealie.Organizer{{Name: label}}})
		if r.IsMain() != want {
			t.Errorf("%q: %v", label, r.IsMain())
		}
	}
	for title, want := range map[string]bool{
		"Thai Sheet Pan Chicken": true, "Braised Lentils with Beets": true, "Lasagna Soup": true, "30-Minute Salmon": true,
		"Cheesy Vegan Enchilada Skillet (30 Minutes!)": true, "Thumbprint Cookies": false, "15 Easy Dutch Oven Recipes": false,
		"7 Day High Protein Diet Meal Plan": false, "Gingerbread Cake": false, "Marinara Sauce": false, "29 Gluten-Free Desserts": false,
	} {
		if LooksLikeMain(title) != want {
			t.Errorf("%q: %v", title, !want)
		}
	}
}

func TestTargets(t *testing.T) {
	got, err := ParseTargets("Fish>=2 dinners, red_meat <= 1")
	if err != nil || !reflect.DeepEqual(got, []Target{{"fish", 2, -1, true}, {"red_meat", 0, 1, false}}) {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"fish", "unicorn>=1", "fish>2"} {
		if _, err := ParseTargets(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func rec(id, protein, grain string, features ...string) Recipe {
	r := Recipe{ID: id, Name: id, Protein: protein, Grain: grain, Features: map[string]bool{}, Minutes: 25}
	r.Staples = staplesIn([]string{protein, grain})
	for _, f := range features {
		r.Features[f] = true
	}
	return r
}

func kitchen() []Recipe {
	out := []Recipe{
		rec("salmon", "salmon", "rice", "fish"), rec("cod", "fish", "potatoes", "fish"),
		rec("lentils", "lentils", "", "legumes"), rec("chili", "beans", "", "legumes"), rec("hummus", "chickpeas", "bread", "legumes"),
		rec("burger", "beef", "bread", "red_meat"), rec("steak", "beef", "potatoes", "red_meat"), rec("ragu", "beef", "pasta", "red_meat"),
	}
	for i := 0; i < 8; i++ {
		out = append(out, rec(fmt.Sprintf("chicken%d", i), "chicken", []string{"rice", "pasta"}[i%2], "poultry"))
	}
	return out
}

var wishes = Settings{Servings: 3, WeeknightMin: 45, ReheatMin: 30, Targets: "fish>=2 dinners, legumes>=3, red_meat<=1"}

func weekOf(p Problem, a Plan) []*Recipe {
	s := newSolver(p)
	var out []*Recipe
	for i := range Slots {
		out = append(out, s.at(a, i))
	}
	return out
}

func assertTargets(t *testing.T, p Problem, a Plan) {
	t.Helper()
	for _, c := range Check(p.Settings, weekOf(p, a)) {
		if !c.OK {
			t.Errorf("%s, has %d", c.Label, c.Have)
		}
	}
}

func TestSolve(t *testing.T) {
	p := Problem{Recipes: kitchen(), Settings: wishes, Seed: "2026-12-20"}
	a := Solve(p)
	assertTargets(t, p, a)
	seen := map[int]bool{}
	for i, r := range a {
		if r < 0 || seen[r] {
			t.Errorf("%s: empty or repeated", Slots[i].Key)
		}
		seen[r] = true
	}
	if !reflect.DeepEqual(a, Solve(p)) {
		t.Error("the same week came out differently")
	}
}

func TestBadPicksAreRepaired(t *testing.T) {
	p := Problem{Recipes: kitchen(), Settings: wishes, Seed: "w", Picks: map[int]int{}}
	for i := range Slots {
		p.Picks[i] = 5 + i%3 // beef every day
	}
	assertTargets(t, p, Solve(p))
	// Good picks stay.
	good := Solve(Problem{Recipes: kitchen(), Settings: wishes, Seed: "other"})
	for i, r := range good {
		p.Picks[i] = r
	}
	same := 0
	for i, r := range Solve(p) {
		if r == good[i] {
			same++
		}
	}
	if same < 8 {
		t.Errorf("only %d of 9 good picks kept", same)
	}
}

func TestFixedLockedAndRecent(t *testing.T) {
	ks := kitchen()
	ks[0].DaysAgo = 5
	mine := rec("mine", "beef", "", "red_meat")
	p := Problem{Recipes: ks, Settings: wishes, Seed: "w", Fixed: map[int]*Recipe{1: &mine, 3: nil}, Locked: map[int]int{4: 2}}
	a := Solve(p)
	if a[1] != -1 || a[3] != -1 || a[4] != 2 {
		t.Fatal(a)
	}
	assertTargets(t, p, a) // their beef is the one allowed
}

func TestFewRecipes(t *testing.T) {
	a := Solve(Problem{Recipes: kitchen()[:2], Settings: wishes, Seed: "w"})
	uses := map[int]int{}
	for _, r := range a {
		uses[r]++
	}
	if uses[0] != 2 || uses[1] != 2 || uses[-1] != 5 {
		t.Fatal(uses) // each twice at most, the rest open
	}
	if a := Solve(Problem{Settings: wishes}); a[0] != -1 {
		t.Fatal(a)
	}
}

func TestAlternatives(t *testing.T) {
	p := Problem{Recipes: kitchen(), Settings: wishes, Seed: "w"}
	a := Solve(p)
	alt := Alternatives(p, a, 2)
	if len(alt) != len(p.Recipes) {
		t.Fatal(len(alt))
	}
	if last := alt[len(alt)-1]; p.Recipes[last].Protein == "chicken" {
		t.Errorf("worst is %s", p.Recipes[last].Name)
	}
}

func TestScale(t *testing.T) {
	sun, fri := Slots[1], Slots[6]
	for _, c := range []struct {
		s    Slot
		n    float64
		want float64
	}{{sun, 4, 1.5}, {sun, 6, 1}, {fri, 4, .75}, {fri, 6, .5}, {sun, 0, 1.5}, {fri, 40, .25}, {sun, 5, 1.25}} {
		if got := Scale(c.s, 3, c.n); got != c.want {
			t.Errorf("%s serves %v: %v, want %v", c.s.Key, c.n, got, c.want)
		}
	}
}

func TestUnderstand(t *testing.T) {
	rs := []Recipe{{Name: "Fish Tacos", Foods: []string{"cod", "tortilla"}}, {Name: "Green Curry", Foods: []string{"spinach", "tofu"}}}
	for text, want := range map[string]Wish{
		"out on Tuesday":              {Skip: true, Slot: 3, Recipe: -1},
		"no lunch Saturday":           {Skip: true, Slot: 7, Recipe: -1},
		"fish tacos on Friday please": {Slot: 6, Recipe: 0},
		"use up the spinach":          {Slot: -1, Recipe: 1},
		"more tacos":                  {Slot: -1, Recipe: 0},
		"beef wellington":             {Slot: -1, Recipe: -1},
		"":                            {Slot: -1, Recipe: -1},
		"try out the tacos on Friday": {Slot: 6, Recipe: 0},
		"we're away next week":        {Slot: -1, Recipe: -1},
		"Wednesday we're eating out":  {Skip: true, Slot: 4, Recipe: -1},
	} {
		got := Understand(text, rs)
		if (got.Recipe < 0 && !got.Skip) != (got.Reason != "") {
			t.Errorf("%q: reason %q", text, got.Reason)
		}
		got.Reason = ""
		if got != want {
			t.Errorf("%q: %+v, want %+v", text, got, want)
		}
	}
}
