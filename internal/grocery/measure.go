package grocery

import "meal-planner/internal/mealie"

// Measure is how much of an ingredient there is, in one unit of its kind:
// "g", "ml", or "count" of Unit ("" = pieces). An empty Kind is no amount, as
// in "to taste".
type Measure struct {
	Kind string  `json:"kind"`
	N    float64 `json:"n"`
	Unit string  `json:"unit"`
}

// MeasureOf converts an ingredient's amount as the grocery list does.
func MeasureOf(in mealie.Ingredient, scale float64) Measure {
	a := toAmount(in, scale)
	return Measure{map[kind]string{volume: "ml", mass: "g", count: "count"}[a.kind], a.n, a.unit}
}
