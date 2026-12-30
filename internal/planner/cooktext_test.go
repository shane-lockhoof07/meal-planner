package planner

import (
	"fmt"
	"reflect"
	"testing"

	"meal-planner/internal/mealie"
)

func TestTimersInAStep(t *testing.T) {
	for text, want := range map[string]string{
		"Simmer for 10 minutes.":                                       "[{10 min 600}]",
		"Bake 25-30 minutes, then rest 5 min.":                         "[{25 to 30 min 1500} {5 min 300}]",
		"Roast for 1 hour and 15 minutes.":                             "[{1 hr 15 min 4500}]",
		"Simmer 1 1/2 hours, or 1½ hours covered.":                     "[{1 1/2 hr 5400}]",
		"Braise for an hour. Sear 30 seconds.":                         "[{1 hr 3600} {30 sec 30}]",
		"Cook for half an hour":                                        "[{1/2 hr 1800}]",
		"Fry until golden, 3 to 4 minutes per side, about 8 minutes.":  "[{3 to 4 min 180} {8 min 480}]",
		"Soak for 18 hours. Add 2 cups of rice. A 30-minute sauce.":    "[{30 min 1800}]",
		"Heat the oven to 400 degrees. Serve 4. Use the minced onion.": "[]",
	} {
		if got := fmt.Sprint(readTimers(text)); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
}

func TestAmountsAsMeasured(t *testing.T) {
	for n, want := range map[float64]string{0.125: "1/8", 1.125: "1 1/8", 0.75: "3/4", 1. / 3: "1/3", 2.98: "3", 0.02: "0.02", 283.4: "283", 1.5: "1 1/2", 7: "7"} {
		if got := kitchen(n); got != want {
			t.Errorf("%v: %q, want %q", n, got, want)
		}
	}
	two := 2.0
	in := &mealie.Ingredient{Quantity: &two, Unit: &mealie.Unit{Name: "cup", PluralName: "cups"}, Food: &mealie.Food{Name: "rice"}, Note: "rinsed"}
	l, _ := ingredientText(*in)
	if got := cookLine(l, in, 1.5); got != "3 cups rice, rinsed" {
		t.Error(got)
	}
	if got := cookLine(l, in, 0.25); got != "1/2 cup rice, rinsed" {
		t.Error(got)
	}
	if got := cookLine(VersionLine{From: -1, Quantity: 2, Unit: "can", Food: "chickpeas"}, nil, 1); got != "2 cans chickpeas" {
		t.Error(got)
	}
	text := &mealie.Ingredient{Note: "salt to taste"}
	l, _ = ingredientText(*text)
	if got := cookLine(l, text, 3); got != "salt to taste" {
		t.Error(got)
	}
}

func TestWhatAStepUses(t *testing.T) {
	foods := []string{"chicken thighs", "chicken broth", "olive oil", "red lentils", "garlic cloves", "ground cumin", "onion"}
	for step, want := range map[string][]int{
		"Pour in the chicken broth and simmer.":     {1},
		"Brown the chicken in the oil.":             {0, 1, 2}, // "chicken" could be both: better one too many
		"Add the lentils, garlic and cumin.":        {3, 4, 5},
		"Stir in the broth, then the red lentils.":  {1, 3},
		"Leave it to rest, and serve on red plates": nil,
	} {
		if got := usedIn(step, foods); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %v, want %v", step, got, want)
		}
	}
}

func TestStepsOfSeveralParagraphs(t *testing.T) {
	r := mealie.Recipe{Instructions: []mealie.Step{{Title: "Sauce", Text: "<p>Chop.</p><p>Fry **gently**.</p>"}, {Text: "One.\n\nTwo &amp; three.\nStill two."}, {Text: " "}}}
	want := []mealie.Step{{Title: "Sauce", Text: "Chop."}, {Text: "Fry gently."}, {Text: "One."}, {Text: "Two & three. Still two."}}
	if got := cookSteps(r); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}
