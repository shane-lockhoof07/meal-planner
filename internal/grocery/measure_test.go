package grocery

import (
	"math"
	"testing"

	"meal-planner/internal/mealie"
)

func TestAMeasureIsInOneUnitOfItsKind(t *testing.T) {
	q := func(n float64) *float64 { return &n }
	for name, x := range map[string]struct {
		in   mealie.Ingredient
		want Measure
	}{
		"pounds":   {mealie.Ingredient{Quantity: q(1), Unit: &mealie.Unit{Name: "pound", StandardQuantity: 1, StandardUnit: "pound"}}, Measure{"g", 907.18, ""}},
		"cups":     {mealie.Ingredient{Quantity: q(.5), Unit: &mealie.Unit{Name: "cup", StandardQuantity: 1, StandardUnit: "cup"}}, Measure{"ml", 236.59, ""}},
		"pieces":   {mealie.Ingredient{Quantity: q(3)}, Measure{"count", 6, ""}},
		"cans":     {mealie.Ingredient{Quantity: q(1), Unit: &mealie.Unit{Name: "Can"}}, Measure{"count", 2, "can"}},
		"to taste": {mealie.Ingredient{}, Measure{}},
	} {
		got := MeasureOf(x.in, 2)
		if got.Kind != x.want.Kind || got.Unit != x.want.Unit || math.Abs(got.N-x.want.N) > .01 {
			t.Errorf("%s: %+v, want %+v", name, got, x.want)
		}
	}
}
