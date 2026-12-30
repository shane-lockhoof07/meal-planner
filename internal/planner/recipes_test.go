package planner

import (
	"reflect"
	"strings"
	"testing"

	"meal-planner/internal/mealie"
)

func TestEditingKeepsWhatReadsTheSame(t *testing.T) {
	two := 2.0
	r := mealie.Recipe{Ingredients: []mealie.Ingredient{
		{Title: "Soup", Quantity: &two, Food: &mealie.Food{Name: "lentils"}, Display: "2 cups lentils"},
		{Note: "salt\nto taste"}, {Note: "salt\nto taste"}},
		Instructions: []mealie.Step{{Title: "Cook", Text: "Boil.\n\nStir."}, {Text: "Serve."}}}
	lines := readLines("# Soup\r\n2 cups lentils\r\n\r\n3 carrots\nsalt to taste\nsalt to taste\nsalt to taste")
	got := keep(lineTexts(r), lines)
	want := []mealie.EditLine{{From: 0, Title: "Soup", Text: "2 cups lentils"}, {From: -1, Text: "3 carrots"},
		{From: 1, Text: "salt to taste"}, {From: 2, Text: "salt to taste"}, {From: -1, Text: "salt to taste"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	// A step of two paragraphs stays one step: an empty line starts the next.
	steps := keep(stepTexts(r), readSteps("# Cook\r\nBoil.\r\nStir.\r\n\r\nServe hot."))
	if want := []mealie.EditLine{{From: 0, Title: "Cook", Text: "Boil.\nStir."}, {From: -1, Text: "Serve hot."}}; !reflect.DeepEqual(steps, want) {
		t.Errorf("%+v", steps)
	}
}

func TestFactsPerServing(t *testing.T) {
	got := strings.Join(facts(&mealie.Nutrition{Calories: "512.4 kcal", Protein: "21g", Fat: ""}), ", ")
	if got != "512 calories, 21 g protein" || facts(nil) != nil {
		t.Error(got)
	}
}
