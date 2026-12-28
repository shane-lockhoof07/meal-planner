package grocery

import (
	"testing"

	"meal-planner/internal/kroger"
)

func product(name, size string, cents int, categories ...string) kroger.Product {
	return kroger.Product{Name: name, Size: size, Cents: cents, Categories: categories, InStore: true}
}

func TestPick(t *testing.T) {
	for name, c := range map[string]struct {
		food, aisle string
		found       []kroger.Product
		want        string
	}{
		"not the baby food": {"carrot", "produce", []kroger.Product{product("Gerber Carrots", "4 oz", 99, "Baby"),
			product("Kroger Whole Carrots", "2 lb", 199, "Produce")}, "Kroger Whole Carrots"},
		"from the right part of the shop": {"spinach", "produce", []kroger.Product{product("Kroger Cut Leaf Spinach", "13.5 oz", 79, "Canned & Packaged"),
			product("Fresh Baby Spinach Clamshell", "10 oz", 399, "Produce")}, "Fresh Baby Spinach Clamshell"},
		"the cheapest for what's in it": {"olive oil", "oils", []kroger.Product{product("Fancy Olive Oil", "8 fl oz", 1299), product("Kroger Olive Oil", "16 fl oz", 699),
			product("Tuna in Olive Oil with Lemon and Herbs", "3 oz", 100)}, "Kroger Olive Oil"},
		"not something else":  {"rice", "grains", []kroger.Product{product("Cauliflower Florets", "12 oz", 250)}, ""},
		"not without a price": {"rice", "grains", []kroger.Product{product("Kroger Rice", "2 lb", 0)}, ""},
	} {
		got, ok := Pick(c.food, c.aisle, c.found)
		if got.Name != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q", name, got.Name)
		}
	}
}

func TestCost(t *testing.T) {
	weight := product("Chicken Thighs", "1 lb", 300)
	weight.ByWeight = true
	for name, c := range map[string]struct {
		n            Need
		p            kroger.Product
		cents, packs int
	}{
		"two packs":            {Need{Grams: 24 * gPerOz}, product("x", "16 oz", 250), 500, 2},
		"just enough":          {Need{Grams: gPerLb}, product("x", "16 oz", 250), 250, 1},
		"by weight":            {Need{Grams: 1.5 * gPerLb}, weight, 450, 0},
		"a cup from a gallon":  {Need{Ml: mlPerCup}, product("x", "1 gal", 399), 399, 1},
		"can't be compared":    {Need{Ml: mlPerCup}, product("x", "2 lb", 399), 399, 1},
		"cans":                 {Need{Pieces: 3, Unit: "can"}, product("x", "15 oz", 89), 267, 3},
		"cloves aren't bulbs":  {Need{Pieces: 6, Unit: "clove"}, product("x", "3 oz", 79), 79, 1},
		"limes, one at a time": {Need{Pieces: 4}, product("x", "1 each", 50), 200, 4},
		"onions from a bag":    {Need{Pieces: 4}, product("x", "3 lb", 299), 299, 1},
	} {
		if cents, packs := Cost(c.n, c.p); cents != c.cents || packs != c.packs {
			t.Errorf("%s: %d cents, %d packs", name, cents, packs)
		}
	}
}

func TestWalk(t *testing.T) {
	items := []Item{{Title: "check"}, {Title: "milk", Food: "milk", Aisle: "dairy products", Shelf: "Dairy"}, {Title: "rice", Food: "rice", Aisle: "grains", Shelf: "Aisle 12"},
		{Title: "beans", Food: "beans", Aisle: "canned goods", Shelf: "Aisle 4"}, {Title: "kale", Food: "kale", Aisle: "produce", Shelf: "Produce"}}
	Walk(items)
	if got := titles(items); got != "kale | beans | rice | milk | check" {
		t.Error(got)
	}
}
