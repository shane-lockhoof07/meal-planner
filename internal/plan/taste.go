package plan

import "math"

// Taste is what the household said about a recipe the last times they ate it.
type Taste struct {
	Liked    bool
	Disliked bool    // planned only when somebody asks for it or puts it there
	Size     string  // of the servings, the last time: small | right | big; "" = not said
	Made     float64 // how much there was then, as a share of what the settings ask for
}

const (
	unwanted  = 1000 // dearer than leaving the meal open, or than anything else in a week
	sizeStep  = 1.25 // what too small or too big changes
	sizeLimit = 2    // never more than this times what the settings ask for, or less than that part of it
)

func quarters(sl Slot, perMeal int, recipeServings float64) float64 {
	need := float64(perMeal)
	if sl.Leftovers {
		need *= 2
	}
	if recipeServings <= 0 {
		recipeServings = 4 // the usual, when the recipe doesn't say
	}
	return need / recipeServings * 4
}

// Share is how much a meal makes compared with what the settings ask for.
func Share(sl Slot, perMeal int, recipeServings, scale float64) float64 {
	if scale <= 0 {
		scale = 1
	}
	return scale * 4 / quarters(sl, perMeal, recipeServings)
}

// Scale is how much of the recipe to make for a slot, going by what was said
// of its servings: from what there was then, a quarter more or less, and at
// least one step of the quarters that amounts go by.
func (r Recipe) Scale(sl Slot, perMeal int) float64 {
	if r.Taste.Size == "" || r.Taste.Made <= 0 {
		return Scale(sl, perMeal, r.Servings)
	}
	const bit = 1e-3 // the share was kept rounded
	need := quarters(sl, perMeal, r.Servings)
	was := need * r.Taste.Made
	n := math.Round(was)
	switch r.Taste.Size {
	case "small":
		n = max(math.Round(was*sizeStep), math.Floor(was+bit)+1)
	case "big":
		n = min(math.Round(was/sizeStep), math.Ceil(was-bit)-1)
	}
	n = min(max(n, math.Ceil(need/sizeLimit-bit)), math.Floor(need*sizeLimit+bit))
	return max(n, 1) / 4
}
