package planner

import (
	"context"
	"errors"
	"strings"
	"testing"

	"meal-planner/internal/mealie"
	"meal-planner/internal/modelhub"
	"meal-planner/internal/plan"
)

func soup() *cooking {
	line := func(q float64, unit, food string) mealie.Ingredient {
		in := mealie.Ingredient{Quantity: &q, Food: &mealie.Food{Name: food}}
		if unit != "" {
			in.Unit = &mealie.Unit{Name: unit}
		}
		return in
	}
	r := mealie.Recipe{ID: "soup", Slug: "soup", Name: "Lentil soup", Servings: 4, Ingredients: []mealie.Ingredient{
		line(2, "cup", "red lentils"), line(3, "", "carrots"), line(4, "cup", "vegetable broth"), line(1, "", "onion")},
		Instructions: []mealie.Step{{Text: "Fry the onion and the carrots."}, {Text: "Add the lentils and the broth, and simmer for 20 minutes."}, {Text: "Blend it."}}}
	r.Ingredients[0].Title = "Soup"
	return &cooking{meal: CookMeal{Date: "2026-12-27", Meal: "dinner", RecipeID: "soup", Scale: 1.5}, recipe: r}
}

// says plays the model: one answer after another, and keeps what it was sent.
func says(sent *[][]modelhub.Message, answers ...string) chatFunc {
	n := 0
	return func(_ context.Context, msgs []modelhub.Message, _ map[string]any) (string, error) {
		*sent = append(*sent, msgs)
		n++
		if n > len(answers) {
			return "", errors.New("no more answers")
		}
		return answers[n-1], nil
	}
}

const chickpeas = `{"answer":"Use chickpeas.","changes":[{"action":"replace","line":1,"quantity":3,"unit":"can","food":"chickpeas","note":"drained","why":"They keep it filling."}],"steps":[{"step":2,"text":"Add the chickpeas and the broth, and simmer for 10 minutes."}]}`

func TestASwapIsOfferedWithItsSteps(t *testing.T) {
	c, sent := soup(), [][]modelhub.Message{}
	c.body.Chat = []CookTurn{{You: true, Text: "Would chickpeas do for the lentils?"}}
	turn, err := c.reply(context.Background(), plan.Defaults(), 2, says(&sent, chickpeas))
	if err != nil || turn.Offer == nil {
		t.Fatal(turn, err)
	}
	if !strings.Contains(sent[0][0].Content, "1. 3 cups red lentils") || !strings.Contains(sent[0][0].Content, "1.5 times") {
		t.Error("the model isn't told tonight's amounts:", sent[0][0].Content)
	}
	if q := sent[0][1].Content; !strings.Contains(q, "step 2 of 3") || !strings.Contains(q, "Would chickpeas do") {
		t.Error(q)
	}
	got := turn.Offer.Result
	// Kept in the recipe's own amounts: 3 cans tonight are 2 in the recipe.
	if l := got.Lines[0]; l.Quantity != 2 || l.From != -1 || l.Title != "Soup" || len(got.Lines) != 4 {
		t.Errorf("%+v", got.Lines)
	}
	if !strings.Contains(got.Steps[1].Text, "chickpeas") || strings.Contains(got.Steps[1].Text, "lentils") {
		t.Error(got.Steps[1].Text)
	}
	if s := swapList(turn.Offer.Swaps); s != "chickpeas instead of red lentils" {
		t.Error(s)
	}
	if n := c.now(); n.Lines[0].Food != "red lentils" || n.Steps[1].Text != c.recipe.Instructions[1].Text {
		t.Error("the recipe changed before anybody accepted it")
	}
}

func TestAForgottenStepIsAskedForAndThenRemarkedOn(t *testing.T) {
	c, sent := soup(), [][]modelhub.Message{}
	c.body.Chat = []CookTurn{{You: true, Text: "Would chickpeas do for the lentils?"}}
	bare := `{"answer":"Use chickpeas.","changes":[{"action":"replace","line":1,"quantity":3,"unit":"can","food":"chickpeas","note":"","why":""}],"steps":[]}`
	turn, err := c.reply(context.Background(), plan.Defaults(), 0, says(&sent, bare, bare, bare))
	if err != nil || turn.Offer == nil || len(sent) != 3 {
		t.Fatal(turn, err, len(sent))
	}
	if last := sent[1][len(sent[1])-1].Content; !strings.Contains(last, "step 2 still uses red lentils") {
		t.Error(last)
	}
	if s := turn.Offer.Result.Steps[1].Text; !strings.HasSuffix(s, "(This time: chickpeas instead of red lentils.)") {
		t.Error(s)
	}
}

func TestWhatTheModelMayNotDo(t *testing.T) {
	st := plan.Defaults()
	st.KeepOut = "peanut"
	change := func(x string) string { return `{"answer":"Try this.","changes":[` + x + `],"steps":[]}` }
	for name, x := range map[string]string{
		"no such line": change(`{"action":"replace","line":9,"quantity":1,"unit":"","food":"rice","note":"","why":""}`),
		"kept out":     change(`{"action":"add","line":0,"quantity":1,"unit":"cup","food":"peanuts","note":"","why":""}`),
		"no food":      change(`{"action":"add","line":0,"quantity":1,"unit":"cup","food":"","note":"","why":""}`),
		"absurd":       change(`{"action":"amount","line":2,"quantity":-3,"unit":"","food":"carrots","note":"","why":""}`),
		"no such step": `{"answer":"Try this.","changes":[{"action":"leave_out","line":4,"quantity":0,"unit":"","food":"","note":"","why":""}],"steps":[{"step":8,"text":"Stir."}]}`,
	} {
		c, sent := soup(), [][]modelhub.Message{}
		c.body.Chat = []CookTurn{{You: true, Text: "help"}}
		turn, err := c.reply(context.Background(), st, 1, says(&sent, x, x, x))
		if err != nil || turn.Offer != nil || !strings.HasPrefix(turn.Text, "Try this.") || len(sent) != 3 {
			t.Errorf("%s: %+v %v %d", name, turn, err, len(sent))
		}
	}
	// Words that aren't an answer at all.
	c, sent := soup(), [][]modelhub.Message{}
	c.body.Chat = []CookTurn{{You: true, Text: "help"}}
	if _, err := c.reply(context.Background(), st, 1, says(&sent, "", "{", "null")); err == nil {
		t.Error("nothing usable, and no error")
	}
	if turn, err := c.reply(context.Background(), st, 1, says(&sent, `{"answer":"Until it's soft.","changes":[],"steps":[]}`)); err != nil || turn.Offer != nil || turn.Text != "Until it's soft." {
		t.Error(turn, err)
	}
}

func TestSwapsAddUp(t *testing.T) {
	c := soup()
	use := func(answer string) *CookOffer {
		t.Helper()
		var sent [][]modelhub.Message
		c.body.Chat = append(c.body.Chat, CookTurn{You: true, Text: "and?"})
		turn, err := c.reply(context.Background(), plan.Defaults(), 1, says(&sent, answer, answer, answer))
		if err != nil || turn.Offer == nil {
			t.Fatal(turn, err)
		}
		c.body.Now = turn.Offer.Result
		return turn.Offer
	}
	use(chickpeas)
	o := use(`{"answer":"White beans then.","changes":[{"action":"replace","line":1,"quantity":3,"unit":"can","food":"white beans","note":"","why":""},{"action":"leave_out","line":4,"quantity":0,"unit":"","food":"","note":"","why":""},{"action":"add","line":0,"quantity":3,"unit":"tablespoon","food":"tahini","note":"","why":""},{"action":"amount","line":2,"quantity":6,"unit":"","food":"carrots","note":"","why":""}],"steps":[{"step":2,"text":"Add the white beans and the broth."}]}`)
	if s := swapList(c.body.Now.Swaps); s != "white beans instead of red lentils; no onion; tahini added; 6 carrots instead of 4 1/2 carrots" {
		t.Error(s)
	}
	if len(o.Brings) != 1 || o.Brings[0] != "sesame" {
		t.Error("tahini is sesame:", o.Brings)
	}
	if s := c.now().Steps[0].Text; !strings.Contains(s, "(This time: without onion.)") {
		t.Error(s)
	}
	if n := len(c.now().Lines); n != 4 {
		t.Error(n)
	}
	if got := saveName("Lentil soup", c.body.Now.Swaps); got != "Lentil soup with white beans and tahini" {
		t.Error(got)
	}
}

func TestTheConversationSoFar(t *testing.T) {
	c := soup()
	c.body.Chat = []CookTurn{
		{You: true, Text: "first"}, {Failed: true, Text: "I couldn't"},
		{You: true, Text: "second"}, {Text: "Swap it.", Offer: &CookOffer{Swaps: []Swap{{From: "onion", To: "leek"}}, State: "declined"}},
		{You: true, Text: "third"}}
	var got []string
	for _, m := range c.messages(plan.Defaults(), 0)[1:] {
		got = append(got, m.Role+": "+m.Content)
	}
	want := "user: second|assistant: Swap it. (You offered: leek instead of onion. They didn't want it.)|user: (They are still getting the ingredients out.)\nthird"
	if s := strings.Join(got, "|"); s != want {
		t.Error(s)
	}
}
