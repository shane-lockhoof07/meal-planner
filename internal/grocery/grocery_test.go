package grocery

import (
	"slices"
	"strings"
	"testing"
	"time"

	"meal-planner/internal/mealie"
)

var week = time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)

var units = map[string]*mealie.Unit{
	"cup":  {Name: "cup", StandardQuantity: 1, StandardUnit: "cup"},
	"tbsp": {Name: "tablespoon", StandardQuantity: .5, StandardUnit: "fluid_ounce"},
	"tsp":  {Name: "teaspoon", StandardQuantity: 1. / 6, StandardUnit: "fluid_ounce"},
	"lb":   {Name: "pound", StandardQuantity: 1, StandardUnit: "pound"},
	"oz":   {Name: "ounce", StandardQuantity: 1, StandardUnit: "ounce"},
	"g":    {Name: "gram", StandardQuantity: 1, StandardUnit: "gram"},
	"can":  {Name: "can"}, "bunch": {Name: "bunch"}, "sprig": {Name: "sprig"},
}

func ing(q float64, unit, food, label, note string) mealie.Ingredient {
	f := &mealie.Food{ID: "id-" + food, Name: food}
	if label != "" {
		f.Label = &mealie.Label{Name: label}
	}
	return mealie.Ingredient{Quantity: &q, Unit: units[unit], Food: f, Note: note}
}

func meal(day int, scale float64, in ...mealie.Ingredient) Meal {
	return Meal{Date: week.AddDate(0, 0, day), Type: "dinner", Recipe: "R", Scale: scale, Lines: in}
}

func titles(items []Item) string {
	var t []string
	for _, i := range items {
		t = append(t, i.Title)
	}
	return strings.Join(t, " | ")
}

func TestAmounts(t *testing.T) {
	for name, c := range map[string]struct {
		in   []mealie.Ingredient
		want string
	}{
		"volumes combine":     {[]mealie.Ingredient{ing(4, "tbsp", "yogurt", "Dairy Products", ""), ing(.5, "cup", "yogurt", "Dairy Products", "")}, "Yogurt, 3/4 cup"},
		"masses combine":      {[]mealie.Ingredient{ing(8, "oz", "salmon", "Seafood", ""), ing(1, "lb", "salmon", "Seafood", "")}, "Salmon, 1 1/2 lb"},
		"grams":               {[]mealie.Ingredient{ing(200, "g", "feta", "Dairy Products", "")}, "Feta, 8 oz"},
		"both amounts":        {[]mealie.Ingredient{ing(2, "", "carrot", "Produce", ""), ing(1, "cup", "carrot", "Produce", "")}, "Carrots, 2 + 1 cup"},
		"pieces round up":     {[]mealie.Ingredient{ing(1.5, "", "onion", "Produce", "")}, "Onions, 2"},
		"unit plural":         {[]mealie.Ingredient{ing(2, "bunch", "kale", "Produce", "")}, "Kale, 2 bunches"},
		"no amount":           {[]mealie.Ingredient{ing(0, "", "lettuce", "Produce", "")}, "Lettuce"},
		"water is left out":   {[]mealie.Ingredient{ing(2, "cup", "water", "", "")}, ""},
		"cooked rice":         {[]mealie.Ingredient{ing(3, "cup", "brown rice", "Grains", "cooked"), ing(1, "cup", "brown rice", "Grains", "")}, "Brown rice, 2 cups"},
		"uncooked rice":       {[]mealie.Ingredient{ing(1, "cup", "brown rice", "Grains", "uncooked")}, "Brown rice, 1 cup"},
		"cooked beans":        {[]mealie.Ingredient{ing(3, "cup", "black bean", "Grains", "cooked")}, "Black bean, 2 cans"},
		"cooked chicken":      {[]mealie.Ingredient{ing(3, "cup", "chicken breast", "Meat", "cooked and shredded")}, "Chicken breast, 1 lb"},
		"cooked unknown":      {[]mealie.Ingredient{ing(1, "cup", "beet", "Produce", "cooked")}, "Beet (cooked), 1 cup"},
		"seasoning":           {[]mealie.Ingredient{ing(1, "tsp", "cumin", "Spices", ""), ing(2, "tbsp", "soy sauce", "Condiments", "")}, "Check at home: 2 things"},
		"fresh herb":          {[]mealie.Ingredient{ing(4, "sprig", "thyme", "Spices", "")}, "Fresh thyme, 4 sprigs"},
		"much of a condiment": {[]mealie.Ingredient{ing(2, "cup", "salsa", "Condiments", "")}, "Salsa, 2 cups"},
		"not parsed":          {[]mealie.Ingredient{{Note: "a handful of olives"}, {}}, "A handful of olives"},
	} {
		if got := titles(Build(week, []Meal{meal(0, 1, c.in...)})); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestScaleOrderAndNotes(t *testing.T) {
	got := Build(week, []Meal{
		meal(0, 1.5, ing(1, "lb", "salmon", "Seafood", "skin-on"), ing(2, "", "lemon", "Produce", "")),
		meal(3, 1, ing(1, "lb", "salmon", "Seafood", ""), ing(1, "tsp", "salt", "Spices", "")),
		meal(1, 2, mealie.Ingredient{Note: "1 <b>odd</b> thing"}),
	})
	if titles(got) != "Lemons, 3 | Salmon, 2 1/2 lb | 1 <b>odd</b> thing (×2) | Check at home: 1 thing" {
		t.Fatal(titles(got))
	}
	h := got[1].HTML
	for _, want := range []string{"Sun dinner, R: 1 1/2 lb (skin-on)", "Wed dinner, R: 1 lb", "freeze", "Week of Dec 20"} {
		if !strings.Contains(h, want) {
			t.Errorf("%q not in %s", want, h)
		}
	}
	if strings.Contains(got[0].HTML, "freeze") {
		t.Error("lemons don't need freezing")
	}
}

func TestOnHand(t *testing.T) {
	in := ing(3, "", "egg", "Dairy Products", "")
	in.Food.OnHand = []string{"family"}
	if got := Build(week, []Meal{meal(0, 1, in)}); got[0].Key != "check" || !strings.Contains(got[0].HTML, "Eggs, 3") {
		t.Fatal(got)
	}
}

func TestSameFoodInOtherWords(t *testing.T) {
	medium := ing(1, "", "yellow onion", "Produce", "")
	medium.Unit = &mealie.Unit{Name: "medium"}
	p := func(q float64, food string) mealie.Ingredient { return ing(q, "", food, "Produce", "") }
	for want, in := range map[string][]mealie.Ingredient{
		"Jalapeños, 3":            {p(1, "jalapeño pepper"), p(1, "jalapeño"), p(1, "Jalapenos")},
		"Onions, 3":               {p(2, "onion"), medium},
		"Scallions, 5":            {p(2, "scallions"), p(3, "green onion")},
		"Garlic, 5 cloves":        {p(3, "garlic cloves"), p(2, "garlic clove")},
		"Red bell peppers, 2":     {p(1, "red bell pepper"), p(1, "bell pepper, red")},
		"Tomatoes, 4":             {p(1, "tomatoes"), p(3, "large tomato")},
		"Feta, 1 cup":             {ing(.5, "cup", "feta cheese", "", ""), ing(.5, "cup", "feta", "", "")},
		"Brown rice, 2 cups":      {ing(3, "cup", "cooked brown rice", "", ""), ing(1, "cup", "brown rice", "", "")},
		"Onion, 1 | Red onion, 1": {p(1, "onion"), p(1, "red onion")},
		"Jalapeño, 1 | Pickled jalapeño, 1 cup":          {ing(1, "cup", "pickled jalapeño", "Produce", ""), ing(1, "", "jalapeño", "", "")},
		"Diced tomato, 1 can | Tomato, 1":                {ing(1, "can", "diced tomato", "Produce", ""), p(1, "tomato")},
		"Cod, 2 1/4 lb":                                  {ing(15, "oz", "cod", "Seafood", ""), ing(1.25, "lb", "cod fillets", "", "")},
		"Salmon fillets, 2 + 1 lb":                       {p(2, "skinless salmon fillets"), ing(1, "lb", "salmon fillet (s)", "", "")},
		"Vegetable stock, 6 cups":                        {ing(3.5, "cup", "low-sodium vegetable broth", "", ""), ing(2.5, "cup", "vegetable stock", "", "")},
		"Limes, 4":                                       {p(3, "lime"), ing(1.5, "tsp", "lime juice", "Beverages", ""), ing(1, "tsp", "fresh lime juice", "", "")},
		"Check at home: 4 things":                        {ing(1, "tsp", "cumin powder", "Other", ""), ing(1, "tsp", "ground cumin", "", ""), ing(1, "tsp", "dried thyme leaves", "", ""), ing(1, "cup", "olive oil", "", ""), ing(1, "tsp", "▢ Pinch cayenne pepper", "", "")},
		"Ground beef, 1 lb | Cotija cheese":              {ing(1, "lb", "ground beef", "", ""), ing(0, "", "▢ Cotija cheese", "", ""), ing(0, "", "▢", "", "")},
		"Fresh thyme, 2 sprigs | Check at home: 1 thing": {ing(2, "sprig", "fresh thyme", "Spices", ""), ing(1, "tsp", "thyme", "Spices", "")},
	} {
		if got := titles(Build(week, []Meal{meal(0, 1, in...)})); got != want {
			t.Errorf("%q, want %q", got, want)
		}
		slices.Reverse(in)
		if got := titles(Build(week, []Meal{meal(0, 1, in...)})); got != want {
			t.Errorf("the other way round: %q, want %q", got, want)
		}
	}
	got := Build(week, []Meal{meal(0, 1, p(1, "jalapeño")), meal(1, 1, p(1, "jalapeño pepper"))})
	if !strings.Contains(got[0].HTML, "Mon dinner, R: 1 [jalapeño pepper]") || len(got[0].Foods) != 2 {
		t.Error(got)
	}
}

func TestSingularAndSeveral(t *testing.T) {
	for many, one := range map[string]string{"berries": "berry", "potatoes": "potato", "radishes": "radish", "peaches": "peach",
		"leaves": "leaf", "olives": "olive", "avocados": "avocado", "carrots": "carrot"} {
		if s := singular(many); s != one || singular(one) != one {
			t.Errorf("singular %s: %s", many, s)
		}
		if s := several(one); s != many || several(many) != many {
			t.Errorf("several %s: %s", one, s)
		}
	}
	for _, w := range []string{"asparagus", "hummus", "couscous", "molasses", "peas", "garlic"} {
		if several(w) != w {
			t.Errorf("several %s: %s", w, several(w))
		}
	}
}
