package grocery

import (
	"reflect"
	"testing"
	"time"

	"meal-planner/internal/mealie"
)

func TestStaples(t *testing.T) {
	sunday := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	meal := func(day int, lines ...mealie.Ingredient) Meal {
		return Meal{Date: sunday.AddDate(0, 0, day), Type: "dinner", Scale: 1, Lines: lines}
	}
	food := func(name string) mealie.Ingredient {
		n := 2.0
		return mealie.Ingredient{Quantity: &n, Unit: &mealie.Unit{Name: "pack"}, Food: &mealie.Food{ID: name, Name: name}}
	}
	got := Staples(sunday, []Meal{
		meal(0, food("chicken breast"), food("salmon"), food("black bean"), food("onion")),
		meal(1, food("chicken thigh"), food("salmon"), food("potato"), food("onion")),
		meal(2, food("black bean"), food("cooked shrimp"), mealie.Ingredient{Display: "3 potatoes, cubed"}),
	})
	want := []string{"Potato, 2 packs (Mon)", "Chicken breast, 2 packs (Sun)", "Chicken thigh, 2 packs (Mon)", "Black bean, 4 packs (Sun, Tue)", "3 potatoes, cubed (Tue)"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
	// Used once, there is nothing to gain.
	if got := Staples(sunday, []Meal{meal(0, food("chicken")), meal(1, food("rice"))}); got != nil {
		t.Errorf("%q", got)
	}
}
