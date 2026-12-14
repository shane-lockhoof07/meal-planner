package grocery

import (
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
		"both amounts":        {[]mealie.Ingredient{ing(2, "", "carrot", "Produce", ""), ing(1, "cup", "carrot", "Produce", "")}, "Carrot, 2 + 1 cup"},
		"pieces round up":     {[]mealie.Ingredient{ing(1.5, "", "onion", "Produce", "")}, "Onion, 2"},
		"unit plural":         {[]mealie.Ingredient{ing(2, "bunch", "kale", "Produce", "")}, "Kale, 2 bunches"},
		"no amount":           {[]mealie.Ingredient{ing(0, "", "lettuce", "Produce", "")}, "Lettuce"},
		"water is left out":   {[]mealie.Ingredient{ing(2, "cup", "water", "", "")}, ""},
		"cooked rice":         {[]mealie.Ingredient{ing(3, "cup", "brown rice", "Grains", "cooked"), ing(1, "cup", "brown rice", "Grains", "")}, "Brown rice, 2 cups"},
		"uncooked rice":       {[]mealie.Ingredient{ing(1, "cup", "brown rice", "Grains", "uncooked")}, "Brown rice, 1 cup"},
		"cooked beans":        {[]mealie.Ingredient{ing(3, "cup", "black bean", "Grains", "cooked")}, "Black bean, 2 cans"},
		"cooked chicken":      {[]mealie.Ingredient{ing(3, "cup", "chicken breast", "Meat", "cooked and shredded")}, "Chicken breast, 1 lb"},
		"cooked unknown":      {[]mealie.Ingredient{ing(1, "cup", "beet", "Produce", "cooked")}, "Beet (cooked), 1 cup"},
		"seasoning":           {[]mealie.Ingredient{ing(1, "tsp", "cumin", "Spices", ""), ing(2, "tbsp", "soy sauce", "Condiments", "")}, "Check at home: 2 things"},
		"fresh herb":          {[]mealie.Ingredient{ing(4, "sprig", "thyme", "Spices", "")}, "Thyme, 4 sprigs"},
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
	if titles(got) != "Lemon, 3 | Salmon, 2 1/2 lb | 1 <b>odd</b> thing (×2) | Check at home: 1 thing" {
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
	if got := Build(week, []Meal{meal(0, 1, in)}); got[0].Key != "check" || !strings.Contains(got[0].HTML, "Egg, 3") {
		t.Fatal(got)
	}
}
