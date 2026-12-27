package grocery

import (
	"strings"
	"testing"

	"meal-planner/internal/mealie"
)

func TestNeverBuy(t *testing.T) {
	text := func(s string) mealie.Ingredient { return mealie.Ingredient{Display: s} }
	for name, c := range map[string]struct {
		in   mealie.Ingredient
		want string
	}{
		"salt":              {ing(1, "tsp", "kosher salt", "Spices", ""), ""},
		"pepper":            {ing(1, "tsp", "freshly ground black pepper", "Spices", ""), ""},
		"plain pepper":      {ing(0, "", "pepper", "", ""), ""},
		"both in one food":  {ing(0, "", "salt and pepper", "", ""), ""},
		"both, elaborate":   {ing(0, "", "sea salt & freshly ground black pepper", "", ""), ""},
		"text":              {text("Salt and pepper to taste"), ""},
		"text with amounts": {text("1/2 tsp. kosher salt"), ""},
		"another salt":      {ing(1, "tsp", "garlic salt", "Spices", ""), "Check at home: 1 thing"},
		"not only salt":     {text("Salt, pepper and paprika"), "Salt, pepper and paprika"},
		"vegetables":        {text("2 peppers, sliced"), "2 peppers, sliced"},
		"bell pepper":       {ing(2, "", "bell pepper", "Produce", ""), "Bell peppers, 2"},
		"chili":             {ing(1, "tsp", "red pepper flake", "Spices", ""), "Check at home: 1 thing"},
	} {
		if got := titles(Build(week, []Meal{meal(0, 1, c.in)}, "salt", "black pepper")); got != c.want {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := titles(Build(week, []Meal{meal(0, 1, ing(1, "tsp", "salt", "Spices", ""))})); got != "Check at home: 1 thing" {
		t.Errorf("nothing to leave out: %q", got)
	}
	// "2 peppers" with the food split off are vegetables too.
	if got := titles(Build(week, []Meal{meal(0, 1, ing(2, "", "pepper", "Produce", ""))}, "black pepper")); got == "" {
		t.Error("the peppers are gone")
	}
}

func TestBuys(t *testing.T) {
	r := mealie.Recipe{Ingredients: []mealie.Ingredient{ing(1, "tsp", "salt", "Spices", ""), ing(1, "tsp", "cumin", "Spices", ""),
		ing(2, "", "yellow onions, diced", "Produce", ""), ing(1, "lb", "chicken thigh", "Meat", ""), ing(1, "", "onion", "Produce", "")}}
	got := Buys(r, "salt")
	if len(got) != 2 || got[0].Food != "food:chicken thigh" || got[0].Fresh || got[1].Food != "food:onion" || !got[1].Fresh {
		t.Errorf("%+v", got)
	}
}

func TestKeepTicks(t *testing.T) {
	list := func(xs ...string) string { return checklist(xs) + "<p>Week of Jan 3</p>" }
	tick := func(h, item string) string {
		i := strings.Index(h, item)
		at := strings.LastIndex(h[:i], `data-checked="false"`)
		return h[:at] + `data-checked="true"` + h[at+len(`data-checked="false"`):]
	}
	old := tick(list("Cumin, 2 tsp", "Olive oil, 1/4 cup", "Bay leaf"), "Cumin")
	got := KeepTicks(old, list("Bay leaf", "Cumin, 1 tbsp", "Paprika, 1 tsp"))
	if strings.Count(got, `data-checked="true"`) != 1 || !strings.Contains(got, box(true)+"<div><p>Cumin, 1 tbsp</p>") {
		t.Error(got)
	}
	if n := list("Cumin"); KeepTicks("<ul><li><p>Cumin</p></li></ul>", n) != n {
		t.Error("a list from before the boxes changed the new one")
	}
	// Vikunja may write the item's attributes in another order.
	if got := KeepTicks(`<ul><li data-type="taskItem" class="x" data-checked="true"><label><input type="checkbox"></label><div><p>Salt &amp; vinegar</p></div></li></ul>`, list("Salt & vinegar")); !strings.Contains(got, `data-checked="true"`) {
		t.Error(got)
	}
}
