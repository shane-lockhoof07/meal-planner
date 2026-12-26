package plan

import (
	"strings"
	"testing"
)

func slotsOf(rs ...*Recipe) []*Recipe {
	return append(rs, make([]*Recipe, len(Slots)-len(rs))...)
}

func dishOf(name string, minutes int, features ...string) *Recipe {
	r := &Recipe{ID: name, Name: name, Minutes: minutes, Features: map[string]bool{}}
	for _, f := range features {
		r.Features[f] = true
	}
	return r
}

func TestAChangeAnswersOnlyForWhatItBreaks(t *testing.T) {
	st := Settings{WeeknightMin: 45, ReheatMin: 30, Targets: "fish>=2 dinners, red_meat<=1", Avoid: "processed_meat"}
	cod, beef, stew := dishOf("Cod", 20, "fish"), dishOf("Beef", 25, "red_meat"), dishOf("Stew", 90)
	lentils, ham := dishOf("Lentils", 25), dishOf("Ham", 20, "processed_meat")
	old := dishOf("Curry", 20)
	old.DaysAgo = 5
	// Sunday lunch, Sunday, Monday, Tuesday, ... One fish dinner: already short.
	before := slotsOf(nil, cod, beef, stew)
	try := func(slot int, r *Recipe) string {
		after := append([]*Recipe{}, before...)
		after[slot] = r
		return strings.Join(Breaks(st, before, after), "; ")
	}
	for name, c := range map[string]struct {
		got, want string
	}{
		"fine, though the week was short of fish": {try(3, lentils), ""},
		"too long for a Thursday":                 {try(5, dishOf("Roast", 80)), "Thursday dinner has 30 at most"},
		"eaten lately":                            {try(3, old), "eaten 5 days before"},
		"twice in the week":                       {try(4, beef), "Monday dinner and Wednesday dinner"},
		"avoided":                                 {try(3, ham), "the household avoids"},
		"takes the only fish":                     {try(1, lentils), "fish dinners: at least 2, and this would make it 0"},
		"a second red meat":                       {try(3, dishOf("Steak", 20, "red_meat")), "red meat: at most 1, and this would make it 2"},
		"not cooking on the fish night":           {try(1, nil), ""},
	} {
		if c.want == "" && c.got != "" || !strings.Contains(c.got, c.want) {
			t.Errorf("%s: %q, want %q", name, c.got, c.want)
		}
	}
}

func TestFoodsAreFoundByNameAndByGroup(t *testing.T) {
	r := Recipe{Name: "Coconut lentil soup", Grain: "rice", Features: map[string]bool{},
		Foods: []string{"red lentil", "coconut milk", "chicken broth", "sweet potato"}}
	for food, want := range map[string]bool{"lentils": true, "potatoes": true, "Rice": true, "dairy": false, "meat": true, "fish": false, "pasta": false, "": false} {
		if got := r.HasFood(food); got != want {
			t.Errorf("%q: %v, want %v", food, got, want)
		}
	}
	for _, c := range []struct {
		in, food string
		want     bool
	}{
		{"eggplant", "egg", false}, {"egg", "eggs", true}, {"nutmeg", "nuts", false}, {"coconut milk", "nut", false}, {"walnut", "nuts", true},
		{"graham cracker", "ham", false}, {"anchovy", "anchovies", true}, {"anchovies", "anchovy", true}, {"strawberry", "strawberries", true},
		{"blueberries", "berries", true}, {"radish", "radishes", true}, {"boneless chicken thigh", "chicken thighs", true}, {"bay leaf", "bay leaves", true},
		{"oyster", "seafood", true}, {"goat cheese", "meat", false}, {"goat cheese", "dairy", true}, {"goat", "meat", true}, {"oyster sauce", "meat", true},
		{"oyster mushroom", "meat", false}, {"worcestershire sauce", "meat", true},
	} {
		if got := (Recipe{Foods: []string{c.in}}).HasFood(c.food); got != c.want {
			t.Errorf("%q in %q: %v", c.food, c.in, got)
		}
	}
	if (Recipe{Foods: []string{"vegetable broth", "tofu"}}).MeatFree() == false {
		t.Error("vegetable broth isn't meat")
	}
	if !(Recipe{Foods: []string{"cream cheese"}}).HasFood("dairy") {
		t.Error("cream cheese is dairy")
	}
}

func TestMovingARepeatIsNoNewRepeat(t *testing.T) {
	curry, soup, cod := dishOf("Curry", 20), dishOf("Soup", 20), dishOf("Cod", 20)
	before := slotsOf(nil, nil, curry, soup, nil, curry)
	if got := Breaks(Settings{}, before, slotsOf(nil, nil, soup, curry, nil, curry)); len(got) != 0 {
		t.Error("moving one of two:", got)
	}
	if got := Breaks(Settings{}, before, slotsOf(nil, nil, curry, curry, cod, curry)); len(got) != 1 {
		t.Error("a third:", got)
	}
}
