package grocery

import (
	"strings"
	"testing"
	"time"

	"meal-planner/internal/kroger"
	"meal-planner/internal/mealie"
)

func product(name, size string, cents int, categories ...string) kroger.Product {
	return kroger.Product{Name: name, Size: size, Cents: cents, Categories: categories, InStore: true}
}

// The names are real ones from a shop's search, with what they were found for.
func TestFits(t *testing.T) {
	for food, names := range map[string]struct{ yes, no []string }{
		"coconut milk":         {[]string{"Thai Kitchen® Unsweetened Coconut Milk", "Kroger® Coconut Milk 13.5 oz Can"}, []string{"Califia Farms Toasted Coconut Almond Milk"}},
		"Thai basil":           {[]string{"Thai Basil", "Fresh Thai Basil Bunch"}, []string{"Thai Basil Chicken Spring Rolls 12.35 oz"}},
		"White cheddar cheese": {[]string{"Kroger® Sharp White Cheddar Cheese Block"}, []string{"Pasta Roni White Cheddar Shells & Cheese", "Annie's™ Organic Shells Pasta and White Cheddar Cheese"}},
		"Fresh dill":           {[]string{"Fresh Dill", "Simple Truth Organic® Dill 0.5 oz"}, []string{"OH SNAP! Chil-Lime Bites Fresh Dill Pickle Snack Pack 3.25 oz"}},
		"Onions":               {[]string{"Fresh Yellow Onions", "Onions - 3 lb Bag"}, []string{"Green Onions", "French's Crispy Fried Onions", "Onion Powder"}},
		"Prawns (shrimp)":      {[]string{"Kroger® Raw Jumbo Shrimp Peeled & Deveined"}, []string{"Jumbo Shrimp Cocktail"}},
		"Tabasco":              {[]string{"TABASCO® Brand Original Red Pepper Sauce"}, []string{"TABASCO® Sriracha Sauce, Hot Sauce"}},
		"Whole milk":           {[]string{"Kroger® Vitamin D Whole Milk Gallon"}, []string{"Smith's™ Skim Milk Half Gallon", "Chocolate Whole Milk"}},
		"Unsalted butter":      {[]string{"Kroger® Unsalted Butter Sticks"}, []string{"Kroger® Salted Butter Sticks", "Unsalted Peanut Butter"}},
		"Heavy cream":          {[]string{"Kroger® Heavy Whipping Cream Quart"}, []string{"Sour Cream"}},
		"Cream-style corn":     {[]string{"Kroger Golden Cream Style Corn - 14.75oz can"}, nil},
		"Pico de Gallo":        {[]string{"La Mexicana® Fresh Pico de Gallo Mild Salsa"}, nil},
		"Parmesan cheese":      {[]string{"Kroger® Parmesan Shredded Cheese"}, []string{"Garlic Parmesan Wing Sauce"}},
		"Jalapeños":            {[]string{"Fresh Jalapeno Peppers"}, []string{"Jalapeno Poppers"}},
		"Red bell peppers":     {[]string{"Fresh Red Bell Pepper"}, []string{"Roasted Red Bell Pepper Hummus"}},
		"Skin-on salmon":       {[]string{"Kroger® Farm Raised Atlantic Salmon Portions"}, []string{"Salmon Burgers", "Vita® Deli Sliced Smoked Wild Nova Salmon"}},
		"Guacamole":            {[]string{"Wholly® Guacamole Chunky Guacamole Mild"}, nil},
		"Cotija cheese":        {[]string{"Cacique® Cotija Part Skim Milk Cheese"}, nil},
		"Ghee":                 {[]string{"Grass Fed Ghee Clarified Butter Spread"}, nil},
		"Pickle":               {[]string{"Mt. Olive Kosher Dill Pickle Spears"}, []string{"Pickle Relish"}},
		"Lemongrass paste":     {[]string{"Gourmet Garden Lemongrass Stir-In Paste"}, nil},
		"Dried chickpeas":      {[]string{"Kroger® Dried Garbanzo Beans"}, []string{"Kroger® Garbanzo Beans"}},
		"Jasmine rice":         {[]string{"Smart Way™ Jasmine Rice"}, []string{"Kroger® Instant Jasmine Rice"}},
		"Black beans":          {[]string{"Kroger® Black Beans"}, nil},
		"Garlic":               {[]string{"Garlic", "Garlic 3 ct"}, []string{"Garlic Powder", "Garlic Bread"}},
	} {
		l := Lookups(food)
		if len(l) == 0 {
			t.Errorf("%s: nothing to look for", food)
			continue
		}
		for _, n := range names.yes {
			if !l[0].fits(n) {
				t.Errorf("%s isn't %q", food, n)
			}
		}
		for _, n := range names.no {
			if l[0].fits(n) {
				t.Errorf("%s is %q", food, n)
			}
		}
	}
}

func TestLookups(t *testing.T) {
	for food, want := range map[string]string{
		"Whole milk": "whole milk", "Japanese eggplants": "japanese eggplant|eggplant", "Prawns (shrimp)": "shrimp",
		"Green chillies": "green chili", "Dried chickpeas": "dried chickpea", "Dried chana dal": "dried chana dal|chana dal", "Homemade Thai Red Curry Paste": "",
	} {
		var got []string
		for _, l := range Lookups(food) {
			got = append(got, l.Term)
		}
		if strings.Join(got, "|") != want {
			t.Errorf("%s: %q", food, got)
		}
	}
}

func TestFitting(t *testing.T) {
	all := []kroger.Product{product("Kroger Cut Leaf Spinach", "13.5 oz", 79, "Canned & Packaged"), product("Gerber Spinach", "4 oz", 99, "Baby"),
		product("Fresh Baby Spinach Clamshell", "10 oz", 399, "Produce"), product("Spinach", "1 bunch", 0, "Produce")}
	l := Lookups("Spinach")[0]
	if got := Fitting(l, "produce", all); len(got) != 1 || got[0].Name != "Fresh Baby Spinach Clamshell" {
		t.Error(got)
	}
	if got := Fitting(l, "produce", all[:2]); len(got) != 0 {
		t.Error("a can for fresh spinach:", got)
	}
}

func TestCoconutMilkToCookWith(t *testing.T) {
	all := []kroger.Product{product("Original Coconut Milk Half Gallon", "1/2 gal", 349, "Dairy"), product("Coconut Milk", "13.5 fl oz", 199, "International")}
	if got := Fitting(Lookups("Coconut milk")[0], "", all); len(got) != 1 || got[0].Cents != 199 {
		t.Error(got)
	}
}

func TestNeedByFood(t *testing.T) {
	week := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	q := func(n float64) *float64 { return &n }
	cup := units["cup"]
	items := Build(week, []Meal{{Scale: 1, Lines: []mealie.Ingredient{
		{Quantity: q(0.5), Unit: cup, Food: &mealie.Food{Name: "fresh dill"}}, {Quantity: q(3), Food: &mealie.Food{Name: "scallion"}},
		{Quantity: q(3), Unit: cup, Food: &mealie.Food{Name: "chicken broth"}}}}})
	packs := map[string]int{}
	for _, it := range items {
		p := map[string]kroger.Product{"fresh dill": product("x", "0.5 oz", 249), "green onion": product("x", "1 each", 119), "chicken broth": product("x", "14.5 oz", 100)}[Plain(it.Food)]
		_, packs[Plain(it.Food)] = Cost(it.Need, p)
	}
	if packs["fresh dill"] != 1 || packs["green onion"] != 1 || packs["chicken broth"] != 2 {
		t.Error(packs)
	}
}

func TestCheapest(t *testing.T) {
	lemons := []kroger.Product{product("Seedless Lemons", "3 lb", 500), product("Lemon", "1 each", 79)}
	if p, _ := Cheapest(Need{Pieces: 1}, lemons); p.Name != "Lemon" {
		t.Error("a bag for one lemon")
	}
	if p, _ := Cheapest(Need{Pieces: 9}, lemons); p.Name != "Seedless Lemons" {
		t.Error("nine lemons, one by one")
	}
	cream := []kroger.Product{product("Quart", "1 qt", 500), product("Half pint", "8 fl oz", 249)}
	if p, _ := Cheapest(Need{Ml: 120}, cream); p.Name != "Half pint" {
		t.Error("a quart for half a cup")
	}
	if _, ok := Cheapest(Need{}, nil); ok {
		t.Error("something out of nothing")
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
		"a cup by weight":      {Need{Ml: 2 * mlPerCup}, product("x", "6 oz", 200), 400, 2},
		"half a gallon":        {Need{Ml: 6 * mlPerCup}, product("x", "1/2 gal", 249), 249, 1},
		"heads of garlic":      {Need{Pieces: 27, Unit: "clove"}, product("x", "1 ct", 67), 201, 3},
		"onions from a bag":    {Need{Pieces: 4}, product("x", "3 lb", 299), 299, 1},
	} {
		if cents, packs := Cost(c.n, c.p); cents != c.cents || packs != c.packs {
			t.Errorf("%s: %d cents, %d packs", name, cents, packs)
		}
	}
}

func TestOnShelf(t *testing.T) {
	for _, c := range []struct{ food, title, aisle, product, want string }{
		{"coconut milk", "Coconut milk, 3 cups", "Aisle 5", "Simple Truth Organic® Unsweetened Coconut Milk", "Aisle 5 · Coconut milk, 3 cups · Simple Truth Organic Unsweetened Coconut Milk"},
		{"garlic", "Garlic, 9 cloves", "Produce table 3", "Garlic", "Produce · Garlic, 9 cloves"},
		{"lime", "Limes, 2", "Produce table 2", "Fresh Small Limes - Each", "Produce · Limes, 2 · Fresh Small Limes"},
		{"corn", "Corn, 1 can", "", "Kroger Whole Kernel Corn - 15.25oz can", "Corn, 1 can · Kroger Whole Kernel Corn"},
	} {
		p := product(c.product, "1 ct", 99)
		p.Aisle = c.aisle
		it, _ := Item{Food: c.food, Title: c.title, HTML: "<p>x</p>"}.OnShelf(p)
		if it.Title != c.want || it.HTML != "<p>x</p>" || !strings.HasPrefix(it.Found, "About $0.99: ") {
			t.Errorf("%q %q %q", it.Title, it.HTML, it.Found)
		}
	}
}

func TestWalk(t *testing.T) {
	items := []Item{{Title: "check"}, {Title: "butter", Food: "butter", Shelf: "Dairy"}, {Title: "milk", Food: "milk", Aisle: "dairy products", Shelf: "Dairy"}, {Title: "rice", Food: "rice", Aisle: "grains", Shelf: "Aisle 12"},
		{Title: "beans", Food: "beans", Aisle: "canned goods", Shelf: "Aisle 4"}, {Title: "kale", Food: "kale", Aisle: "produce", Shelf: "Produce"}}
	Walk(items)
	if got := titles(items); got != "kale | beans | rice | butter | milk | check" {
		t.Error(got)
	}
}
