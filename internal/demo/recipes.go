package demo

import (
	"fmt"
	"strings"

	"meal-planner/internal/mealie"
	"meal-planner/internal/planner"
)

// recipes are made up: enough main courses for two weeks without repeats, and
// a dessert, which the planner leaves out.
func recipes() []mealie.Recipe {
	return []mealie.Recipe{
		recipe("Salmon and quinoa bowls", 4, 35, "Dinner", "1.5 pound salmon", "1.5 cup quinoa", "3 carrot", "1 head broccoli"),
		recipe("Cod tacos", 4, 25, "Dinner", "1.25 pound cod", "12 tortilla", "0.5 head cabbage", "2 avocado", "2 lime"),
		recipe("Trout with potatoes", 4, 40, "Dinner", "4 trout", "2 pound potato", "1 pound green bean", "1 lemon"),
		recipe("Shrimp noodles", 4, 25, "Dinner", "1 pound shrimp", "12 ounce noodle", "2 bell pepper", "2 bok choy"),
		recipe("Lentil soup", 6, 45, "Dinner", "2 cup lentil", "4 carrot", "3 celery", "1 onion", "5 ounce spinach"),
		recipe("Chickpea curry", 4, 30, "Dinner", "2 can chickpea", "1.5 cup brown rice", "5 ounce spinach", "1 can tomato", "1 onion"),
		recipe("Black bean chili", 6, 45, "Dinner", "3 can black bean", "2 can tomato", "2 bell pepper", "1 onion"),
		recipe("White bean and kale stew", 4, 35, "Dinner", "2 can white bean", "1 bunch kale", "3 carrot", "1 onion"),
		recipe("Lemon chicken and farro", 4, 40, "Dinner", "1.5 pound chicken", "1.5 cup farro", "2 zucchini", "2 lemon"),
		recipe("Roast chicken and roots", 5, 85, "Dinner", "4 pound chicken", "2 pound potato", "4 carrot", "1 onion"),
		recipe("Turkey wraps", 4, 20, "Lunch", "1 pound turkey", "8 whole wheat tortilla", "1 head lettuce", "2 tomato"),
		recipe("Chicken and barley soup", 6, 50, "Dinner", "1.5 pound chicken", "1 cup barley", "3 carrot", "3 celery"),
		recipe("Tofu stir-fry", 4, 25, "Dinner", "2 block tofu", "1.5 cup brown rice", "1 head broccoli", "2 bell pepper"),
		recipe("Spinach omelette", 3, 15, "Lunch", "8 egg", "5 ounce spinach", "8 ounce mushroom"),
		recipe("Pasta with tomato and beans", 4, 25, "Dinner", "12 ounce pasta", "1 can white bean", "2 can tomato", "5 ounce arugula"),
		recipe("Beef and barley stew", 6, 110, "Dinner", "2 pound beef", "1 cup barley", "4 carrot", "3 celery", "1 onion"),
		recipe("Burgers", 4, 30, "Dinner", "1.5 pound ground beef", "4 bun", "1 head lettuce", "2 tomato"),
		recipe("Pork and cabbage", 4, 40, "Dinner", "1.5 pound pork", "1 head cabbage", "2 apple"),
		recipe("Squash and farro salad", 4, 45, "Lunch", "1 butternut squash", "1.5 cup farro", "1 bunch kale", "1 can chickpea"),
		recipe("Oat and apple crumble", 6, 50, "Dessert", "5 apple", "1.5 cup oat", "0.5 cup sugar"),
	}
}

var units = map[string]bool{"pound": true, "cup": true, "ounce": true, "can": true, "head": true, "bunch": true, "block": true}

// recipe takes ingredients as "1.5 cup quinoa" or "3 carrot".
func recipe(name string, servings float64, minutes int, category string, lines ...string) mealie.Recipe {
	slug := strings.ReplaceAll(strings.ToLower(name), " ", "-")
	r := mealie.Recipe{ID: slug, Slug: slug, Name: name, Servings: servings, TotalTime: fmt.Sprintf("%d minutes", minutes),
		UpdatedAt: "1", Image: "1", Categories: []mealie.Organizer{{Name: category, Slug: strings.ToLower(category)}}}
	for _, l := range lines {
		amount, food, _ := strings.Cut(l, " ")
		in := mealie.Ingredient{Quantity: new(float64), Display: l, OriginalText: l}
		_, _ = fmt.Sscan(amount, in.Quantity)
		if unit, rest, ok := strings.Cut(food, " "); ok && units[unit] {
			in.Unit, food = &mealie.Unit{Name: unit}, rest
		}
		in.Food = &mealie.Food{ID: strings.ReplaceAll(food, " ", "-"), Name: food}
		r.Ingredients = append(r.Ingredients, in)
	}
	todo := steps[name]
	if todo == nil {
		first := r.Ingredients[0].Food.Name
		todo = []string{"Wash and cut the vegetables, and get the rest out.", fmt.Sprintf("Cook the %s until it's done, about %d minutes.", first, max(minutes-15, 5)), "Add everything else, and cook it through for 5 to 10 minutes.", "Taste, season and serve."}
	}
	for _, s := range todo {
		r.Instructions = append(r.Instructions, mealie.Step{Text: s})
	}
	return r
}

// steps are written out where there is something to see: a version, something
// to start ahead, or a swap while cooking.
var steps = map[string][]string{"Lemon chicken and farro": {
	"Marinate the chicken in lemon juice, oil and garlic for 3 hours.",
	"Cook the farro.",
	"Fry the chicken with the zucchini, and serve over the farro.",
}, "Black bean chili": {
	"Soak the dried beans for 10 hours.",
	"Simmer everything until the beans are soft.",
}, "Chickpea curry": {
	"Cook the brown rice.",
	"Fry the chopped onion with curry spices until soft, about 8 minutes.",
	"Add the tomato and the drained chickpeas, and simmer for 10 minutes.",
	"Stir in the spinach until it wilts, and serve over the rice.",
}}

// noSpinach is an answer while cooking the chickpea curry, as a model might
// write it.
const noSpinach = `{"answer":"Use kale instead. It's a bit chewier and more bitter, so slice it thin and give it a few minutes longer.",
"changes":[{"action":"replace","line":3,"quantity":4,"unit":"ounce","food":"kale","note":"stems out, sliced thin","why":"It does the same for the colour and holds up in the sauce."}],
"steps":[{"step":4,"text":"Stir in the kale and cook for 5 minutes until it's tender, then serve over the rice."}]}`

// curry is a version as a model might write it: the demo has no model.
var curry = planner.Rewrite{Minutes: 15,
	Lines: []planner.VersionLine{
		{From: -1, Quantity: 1, Unit: "jar", Food: "tikka masala simmer sauce", Premade: true},
		{From: 0, Quantity: 2, Unit: "can", Food: "chickpea"},
		{From: -1, Quantity: 2, Unit: "packet", Food: "ready-cooked brown rice", Premade: true},
		{From: 2, Quantity: 5, Unit: "ounce", Food: "spinach"},
		{From: -1, Quantity: 1, Food: "lemon"},
	},
	Steps: []string{
		"Warm the simmer sauce in a wide pan with the drained chickpeas for 8 minutes.",
		"Stir in the spinach until it wilts, and squeeze in half of the lemon.",
		"Heat the ready-cooked rice as its packet says, and serve with the rest of the lemon in wedges.",
	},
	Flavours: []planner.Flavour{{What: "warm curry spices and tomato", From: "tikka masala simmer sauce"}, {What: "soft greens", From: "spinach"}},
	Swaps: []planner.Swap{
		{From: "tomato, onion and spices", To: "tikka masala simmer sauce", Why: "The jar has all three, cooked down already."},
		{From: "brown rice", To: "ready-cooked brown rice", Why: "Two minutes instead of forty."},
		{From: "nothing", To: "lemon", Why: "Something fresh and sharp lifts a sauce from a jar."},
	}}
