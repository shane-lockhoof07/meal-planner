package planner

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"meal-planner/internal/modelhub"
	"meal-planner/internal/plan"
)

// bare is a recipe without the foods asked about: for its own, the swaps are
// ready-made and not told as facts.
func bare() *cooking {
	return &cooking{meal: CookMeal{Scale: 1}, recipe: evalRecipe("x", []string{"1|cup|water"}, "Boil it.")}
}

func TestFactsForAQuestion(t *testing.T) {
	c := bare()
	for q, want := range map[string]string{
		"I forgot the lentils":                             "Instead of lentil: canned or cooked beans",
		"no coconut milk":                                  "Instead of coconut milk: cream",
		"How many teaspoons are 3 tablespoons?":            "3 tablespoons is about 9 teaspoons.",
		"how many tablespoons in 1/4 cup":                  "1/4 cups is about 4 tablespoons.",
		"what is 2 cups of flour in grams":                 "2 cups of flour is about 240 grams.",
		"how many cups is 100 g of sugar":                  "100 grams of sugar is about 1/2 cups.",
		"what's 425 F in celsius?":                         "425 F is 218 C.",
		"200°C?":                                           "200 C is 392 F.",
		"The chicken is at 150 degrees inside, is it done": "165 F",
	} {
		if got := strings.Join(c.facts(plan.Defaults(), q), " "); !strings.Contains(got, want) {
			t.Errorf("%s: %q", q, got)
		}
	}
	for q, want := range map[string]string{"It's too salty!": "Too salty: thin it", "this is way too thin": "Too thin", "the bottom burnt": "Burnt", "is it vegan": "Nothing here has"} {
		if got := strings.Join(c.facts(plan.Defaults(), q), " "); !strings.Contains(got, want) {
			t.Errorf("%s: %q", q, got)
		}
	}
	for _, q := range []string{"How long does it simmer?", "how many grams is a cup of gravel", "Thanks!"} {
		if got := c.facts(plan.Defaults(), q); len(got) != 0 {
			t.Errorf("%s: %q", q, got)
		}
	}
	// The coconut's milk is no milk.
	if got := strings.Join(c.facts(plan.Defaults(), "no coconut milk"), " "); strings.Contains(got, "Instead of milk") {
		t.Error(got)
	}
}

func TestFactsLeaveOutWhatIsKeptOut(t *testing.T) {
	st := plan.Defaults()
	st.KeepOut = "nut, dairy"
	got := strings.Join(bare().facts(st, "I have no tahini and no cream"), " ")
	if strings.Contains(got, "cashew") || strings.Contains(got, "yogurt") || strings.Contains(got, "butter;") || !strings.Contains(got, "sunflower") || !strings.Contains(got, "coconut milk") {
		t.Error(got)
	}
	// All the names can be found, and name what they bring.
	for name, list := range swapFacts {
		if !strings.Contains(strings.Join(bare().facts(plan.Defaults(), "no "+name), " "), "Instead of "+name+":") {
			t.Errorf("%s isn't found", name)
		}
		for _, s := range list {
			if len(s.to) == 0 {
				t.Errorf("%s: %q doesn't say what it brings", name, s.text)
			}
		}
	}
}

func TestTheModelGetsTheFacts(t *testing.T) {
	c, sent := soup(), [][]modelhub.Message{}
	c.body.Chat = []CookTurn{{You: true, Text: "I forgot the lentils"}, {Text: "Use beans."}, {You: true, Text: "I don't have those either"}}
	if _, err := c.reply(context.Background(), plan.Defaults(), 1, says(&sent, `{"answer":"Split peas.","changes":[],"steps":[]}`)); err != nil {
		t.Fatal(err)
	}
	if last := sent[0][len(sent[0])-1].Content; !strings.Contains(last, "Ready-made changes") || !strings.Contains(last, "split peas") {
		t.Error("a follow-up has none of what it's about:", last)
	}
}

func TestEvalComparesModels(t *testing.T) {
	p := setup(t).p
	var stood []string
	asked := map[string]int{}
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model string
			Body  struct{ Messages []modelhub.Message }
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		switch {
		case r.URL.Path == "/api/stand-in":
			stood = append(stood, r.Method+in.Model)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost:
			asked[in.Model]++
			io.WriteString(w, `{"id":1,"state":"queued"}`)
		default: // right about the sums, and about nothing else
			b, _ := json.Marshal(map[string]any{"message": map[string]string{"content": `{"answer":"That is 9, or 218, or 165, after 20 minutes.","changes":[],"steps":[]}`}})
			io.WriteString(w, `{"id":1,"state":"done","result":`+string(b)+`}`)
		}
	}))
	defer hub.Close()
	p.HubURL, p.Model = hub.URL, "big"
	sealed, _ := p.Keys.Seal(ConnectionContext("model-hub"), "x")
	if err := p.Store.SetConnection(context.Background(), "model-hub", sealed); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := p.EvalModels(context.Background(), &out, []string{"small", "big"}, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "9/27") || asked["small"] != asked["big"] || asked["small"] < 28 {
		t.Error(out.String(), asked)
	}
	if !slices.Contains(stood, "PUTsmall") || slices.Contains(stood, "PUTbig") || stood[len(stood)-1] != "DELETE" {
		t.Error(stood)
	}

	// While cooking: told once, however often the page is asked for.
	stood, p.CookModel = nil, "small"
	for range 3 {
		if err := p.Warm(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(stood) != 1 || stood[0] != "PUTsmall" {
		t.Error(stood)
	}
	if p.CookModel = "big"; p.Warms() {
		t.Error("the usual model needs no warming")
	}
}
