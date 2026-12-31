package planner

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"meal-planner/internal/mealie"
	"meal-planner/internal/modelhub"
	"meal-planner/internal/plan"
)

func evalCooking(name, question string) *cooking {
	for _, x := range evalCases() {
		if x.name == name {
			c := &cooking{meal: CookMeal{Scale: 1}, recipe: x.recipe}
			c.body.Chat = []CookTurn{{You: true, Text: question}}
			return c
		}
	}
	panic(name)
}

func TestReadyMadeSwapsAllWork(t *testing.T) {
	for name, specs := range readySwaps {
		if readyFor(name) != name {
			t.Errorf("%s is taken for %q", name, readyFor(name))
		}
		for _, spec := range specs {
			unit := "cup"
			if per, _, ok := strings.Cut(spec, " = "); ok {
				_, unit, _ = strings.Cut(per, " ")
			}
			parts, _, ok := mix(spec, 2, unit)
			if !ok || len(parts) == 0 {
				t.Errorf("%s: %q can't be read", name, spec)
			}
			for _, p := range parts {
				if p.quantity <= 0 || p.food == "" || strings.ContainsAny(p.food, "|=+0123456789") {
					t.Errorf("%s: %q gives %+v", name, spec, p)
				}
			}
		}
	}
	for food, want := range map[string]string{"heavy cream": "cream", "full-fat coconut milk": "coconut milk", "rice noodles": "noodle", "almond flour": "", "peanut butter": "peanut butter",
		"almond butter": "", "unsalted butter": "butter", "chicken thighs": "chicken", "chicken broth": "broth", "green beans": "", "black beans": "bean", "cooked lentils": "", "red lentils": "lentil", "egg noodles": "noodle",
		"rice vinegar": "vinegar", "parmesan cheese": "parmesan", "eggplant": "eggplant", "baking soda": "", "ice cream": "", "tomato sauce": "", "soy sauce": "soy sauce", "garlic cloves": "garlic"} {
		if got := readyFor(food); got != want {
			t.Errorf("%s: %q, not %q", food, got, want)
		}
	}
}

func TestTheModelOnlyNamesASwap(t *testing.T) {
	for _, x := range []struct{ of, q, answer, swaps, step string }{
		{"no buttermilk", "I don't have buttermilk", `{"answer":"Sour some milk.","apply":["A"]}`, "milk instead of buttermilk; lemon juice added", "Beat the milk and lemon juice with the eggs and stir into the flour. (Stir the lemon juice into the milk and let it stand for 5 minutes.)"},
		// Named in words only, or with a muddle of its own.
		{"no cream, dairy kept out", "I'm out of cream", `{"answer":"Replace the heavy cream with full-fat coconut milk.","apply":[],"changes":[]}`, "coconut milk instead of heavy cream", "Blend, and stir in the coconut milk. (It tastes a little of coconut.)"},
		{"no buttermilk", "I don't have buttermilk", `{"answer":"Use milk with lemon juice.","changes":[{"action":"leave_out","line":3},{"action":"amount","line":2,"quantity":0.5,"unit":"cup"}]}`, "milk instead of buttermilk; lemon juice added", ""},
		{"leave it out", "We hate cilantro, leave it out", `{"answer":"Skip it then.","apply":[]}`, "no cilantro", "Scatter the cilantro over it. (This time: without cilantro.)"},
		{"more of it", "Make it with twice the cumin please", `{"answer":"Good idea.","apply":[]}`, "2 teaspoons cumin instead of 1 teaspoon cumin", ""},
		{"no egg", "I don't have an egg for this", `{"answer":"Flaxseed.","apply":["A"]}`, "ground flaxseed instead of egg; water added", "Mix the ground beef, ground flaxseed and breadcrumbs and shape into balls."},
		{"no wine", "We don't have any white wine", `{"answer":"Broth.","apply":["A"]}`, "broth instead of white wine; lemon juice added", "pour in the broth and lemon juice and let"},
	} {
		c, sent := evalCooking(x.of, x.q), [][]modelhub.Message{}
		turn, err := c.reply(context.Background(), plan.Defaults(), 1, says(&sent, x.answer))
		if err != nil || turn.Offer == nil {
			t.Errorf("%s: %+v %v", x.q, turn, err)
			continue
		}
		if s := swapList(turn.Offer.Swaps); s != x.swaps {
			t.Errorf("%s: %s", x.q, s)
		}
		if x.step != "" && !slices.ContainsFunc(turn.Offer.Result.Steps, func(s mealie.Step) bool { return strings.Contains(s.Text, x.step) }) {
			t.Errorf("%s: %+v", x.q, turn.Offer.Result.Steps)
		}
	}
}

func TestReadyMadeSwapsGoByTonight(t *testing.T) {
	c := soup() // 2 cups of lentils, times 1.5
	list := c.ready(plan.Defaults(), "I forgot the lentils", "")
	if len(list) != 3 || !strings.HasPrefix(list[0].text, "9 cups canned chickpeas instead of 3 cups red lentils") {
		t.Fatalf("%+v", list)
	}
	r := cookReply{Answer: "x"}
	c.apply(list[:1], &r)
	o, wrong, loose := c.offer(r, plan.Defaults().FoodRules())
	if o == nil || len(wrong)+len(loose) > 0 || o.Result.Lines[0].Quantity != 6 || o.Result.Lines[0].Title != "Soup" {
		t.Errorf("%+v %v %v", o, wrong, loose)
	}
	if s := o.Result.Steps[1].Text; s != "Add the canned chickpeas and the broth, and simmer for 20 minutes. (They're cooked already, so about 10 minutes is enough.)" {
		t.Error(s)
	}
	// What was said before isn't said again.
	c.body.Chat = []CookTurn{{You: true, Text: "I forgot the lentils"}, {Text: "Use canned chickpeas."}, {You: true, Text: "I don't have those either"}}
	if list := c.readyNow(plan.Defaults(), c.body.Chat, 2); len(list) != 2 || !strings.Contains(list[0].text, "white beans") {
		t.Errorf("%+v", list)
	}
	st := plan.Defaults()
	st.KeepOut = "dairy, nut"
	for _, x := range evalCooking("no tahini, peanuts kept out", "").ready(st, "no tahini", "") {
		if strings.Contains(x.text, "cashew") || strings.Contains(x.text, "yogurt") {
			t.Error("kept out:", x.text)
		}
	}
	for _, q := range []string{"How long does it simmer?", "Is the broth hot enough?", "Thanks!"} {
		if list := c.ready(plan.Defaults(), q, ""); len(list) > 0 {
			t.Errorf("%s: %+v", q, list)
		}
	}
}

func TestAskedOnceMoreWhenNoSwapIsNamed(t *testing.T) {
	c, sent := evalCooking("no idea", "I have no idea when the lentils are done, how do I tell?"), [][]modelhub.Message{}
	a := `{"answer":"Bite one: it should be soft.","apply":[],"changes":[],"steps":[]}`
	turn, err := c.reply(context.Background(), plan.Defaults(), 2, says(&sent, a, a, a))
	if err != nil || turn.Offer != nil || len(sent) != 2 {
		t.Error(turn, err, len(sent))
	}
}

func TestAnAllergyIsAnsweredByTheNames(t *testing.T) {
	answer := func(text string) string {
		b, _ := json.Marshal(map[string]any{"answer": text, "changes": []any{}, "steps": []any{}})
		return string(b)
	}
	for _, x := range []struct{ of, q, says, want string }{
		{"an allergy", "Is this safe for somebody with a wheat allergy?", "No, tahini has sesame.", "Noodles, soy sauce usually has wheat or gluten. Other things can have it too, so read the labels. No, tahini has sesame."},
		{"an allergy", "Is this safe for somebody with a wheat allergy?", "No: the noodles are wheat.", "Noodles, soy sauce usually has wheat or gluten. Other things can have it too, so read the labels. No: the noodles are wheat."},
		{"how long", "Is this gluten-free?", "Yes, it's safe.", "Nothing here has wheat or gluten by its name. Other things can have it too, so read the labels."},
		{"dairy in it", "Does this contain dairy?", "No.", "Parmesan usually has milk. Other things can have it too, so read the labels. No."},
	} {
		c, sent := evalCooking(x.of, x.q), [][]modelhub.Message{}
		turn, err := c.reply(context.Background(), plan.Defaults(), 0, says(&sent, answer(x.says)))
		if err != nil || turn.Text != x.want {
			t.Errorf("%s: %q %v", x.q, turn.Text, err)
		}
	}
	for food, bad := range map[string]string{"coconut milk": "milk", "rice noodles": "wheat", "peanut butter": "milk", "eggplant": "egg"} {
		c := &cooking{meal: CookMeal{Scale: 1}, recipe: evalRecipe("x", []string{"1|cup|" + food}, "Cook.")}
		if say, has := c.allergy(asked(plan.Defaults(), []CookTurn{{You: true, Text: "allergic to " + bad}}, 0)); len(has) > 0 {
			t.Error(food, say)
		}
	}
}

func TestWhatIsCalledFreeOfSomethingGetsTheLabel(t *testing.T) {
	for text, want := range map[string]bool{
		"Use tamari instead of soy sauce to get a similar flavor without the gluten.": true,
		"Use sunflower seed butter as a safe nut-free substitute for the tahini.":     true,
		"Tamari is usually gluten-free, but read the label.":                          false,
		"Simmer it without the lid for 5 minutes.":                                    false,
		"There are no eggs to beat, so go on.":                                        false,
	} {
		c, sent := evalCooking("how long", "Any tips?"), [][]modelhub.Message{}
		b, _ := json.Marshal(map[string]any{"answer": text, "changes": []any{}, "steps": []any{}})
		turn, err := c.reply(context.Background(), plan.Defaults(), 0, says(&sent, string(b)))
		if err != nil || strings.HasSuffix(turn.Text, "go by the label.") != want {
			t.Errorf("%q %v", turn.Text, err)
		}
	}
}

func TestHalfANameIsEnoughTheSecondTime(t *testing.T) {
	c, sent := evalCooking("no wine", "We don't have any white wine, what now?"), [][]modelhub.Message{}
	a := `{"answer":"Use the broth you already have.","apply":[],"changes":[],"steps":[]}`
	turn, err := c.reply(context.Background(), plan.Defaults(), 2, says(&sent, a, a))
	if err != nil || turn.Offer == nil || len(sent) != 2 || swapList(turn.Offer.Swaps) != "broth instead of white wine; lemon juice added" {
		t.Errorf("%+v %v %d", turn, err, len(sent))
	}
}
