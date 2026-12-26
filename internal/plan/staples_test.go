package plan

import (
	"fmt"
	"reflect"
	"testing"

	"meal-planner/internal/mealie"
)

func TestStapleOf(t *testing.T) {
	for food, want := range map[string]string{
		"chicken breast": "chicken", "boneless chicken thighs": "chicken", "ground beef": "ground beef", "beef chuck roast": "beef",
		"brown rice": "rice", "jasmine rice": "rice", "rice noodles": "rice noodles", "egg noodle": "noodles", "potatoes": "potatoes",
		"sweet potato": "sweet potatoes", "black beans": "black beans", "cannellini beans": "white beans", "red lentils": "lentils",
		"chickpeas": "chickpeas", "spaghetti": "pasta",
		// Cooked fresh, or only named after one.
		"salmon": "", "shrimp": "", "cod fillet": "", "chicken broth": "", "rice vinegar": "", "rice flour": "", "green beans": "",
		"bean sprouts": "", "potato starch": "", "cauliflower rice": "", "goat cheese": "", "tortilla": "", "bread": "", "egg": "",
	} {
		if got := StapleOf(food); got != want {
			t.Errorf("%s: %q, want %q", food, got, want)
		}
	}
	// Every carb counts, not only the first.
	r := Describe(mealie.Recipe{Name: "Curry", Ingredients: foods("potato", "chickpea", "basmati rice")})
	if !reflect.DeepEqual(r.Staples, []string{"potatoes", "chickpeas", "rice"}) {
		t.Error(r.Staples)
	}
}

func cook(name string, names ...string) Recipe {
	r := Describe(mealie.Recipe{ID: name, Name: name, Ingredients: foods(names...)})
	r.Minutes = 25
	return r
}

// pantry has recipes that go together and recipes that go with nothing.
func pantry() []Recipe {
	return []Recipe{
		cook("Prawn wraps", "shrimp", "tortilla", "cabbage"), cook("Pea curry", "chickpea", "potato", "rice", "spinach"),
		cook("Tray salmon", "salmon", "carrot", "cauliflower"), cook("Salmon ramen", "salmon", "noodle"),
		cook("Lime salmon", "salmon", "bell pepper"), cook("Salmon rice bowl", "salmon", "brown rice", "carrot"),
		cook("Lentils and rice", "lentil", "rice", "onion"), cook("Bean tacos", "black bean", "tortilla"),
		cook("Cod and potatoes", "cod", "potato"), cook("Tofu stir-fry", "tofu", "jasmine rice", "broccoli"),
		cook("Chicken roast", "chicken thigh", "potato"), cook("Chicken pasta", "chicken breast", "penne"),
		cook("Chicken salad", "chicken breast", "lettuce"), cook("Bean soup", "black bean", "celery"),
		cook("Omelette", "egg", "spinach"), cook("Burgers", "ground beef", "bun"),
	}
}

func assertShared(t *testing.T, p Problem, a Plan) {
	t.Helper()
	s := newSolver(p)
	for _, b := range batches {
		if s.batchCost(a, b) >= noStaple {
			var names []string
			for _, i := range b {
				if r := s.at(a, i); r != nil {
					names = append(names, r.Name)
				}
			}
			t.Errorf("%s: nothing to cook once in %q", p.Seed, names)
		}
	}
}

func TestBatchesShareAStaple(t *testing.T) {
	for w := 0; w < 20; w++ {
		p := Problem{Recipes: pantry(), Settings: wishes, Seed: fmt.Sprint("week ", w)}
		a := Solve(p)
		assertShared(t, p, a)
		assertTargets(t, p, a)
	}
}

// Picks as a model might make them: Monday and Tuesday have nothing in
// common, and Wednesday to Friday is salmon, cooked from scratch each time.
func TestPicksWithoutAStapleAreRepaired(t *testing.T) {
	p := Problem{Recipes: pantry(), Settings: wishes, Seed: "w", Picks: map[int]int{0: 5, 1: 14, 2: 0, 3: 1, 4: 2, 5: 3, 6: 4, 7: 7, 8: 8}}
	picked := make(Plan, len(Slots))
	for i, r := range p.Picks {
		picked[i] = r
	}
	s := newSolver(p)
	for _, b := range batches {
		if s.batchCost(picked, b) != noStaple {
			t.Fatal("these picks should share nothing")
		}
	}
	a := Solve(p)
	assertShared(t, p, a)
	assertTargets(t, p, a)
}

// What people planned stays; the rest of the batch is fitted around it.
func TestBatchFitsWhatIsPlanned(t *testing.T) {
	mine := cook("Mine", "pork", "potato")
	p := Problem{Recipes: pantry(), Settings: wishes, Seed: "w", Fixed: map[int]*Recipe{1: &mine}, Locked: map[int]int{4: 3}}
	a := Solve(p)
	if a[1] != -1 || a[4] != 3 {
		t.Fatal(a)
	}
	assertShared(t, p, a)
}
