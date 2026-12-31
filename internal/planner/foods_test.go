package planner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"meal-planner/internal/kroger"
	"meal-planner/internal/mealie"
	"meal-planner/internal/modelhub"
	"meal-planner/internal/plan"
	"meal-planner/internal/store"
)

func said(text, changes string) string {
	return fmt.Sprintf(`{"answer":%q,"changes":[%s],"steps":[]}`, text, changes)
}

func addFood(food string) string {
	return fmt.Sprintf(`{"action":"add","line":0,"quantity":1,"unit":"cup","food":%q,"note":"","why":""}`, food)
}

// uses makes a recipe an ingredient of another.
func uses(r mealie.Recipe, id, as string) mealie.Recipe {
	r.Ingredients = append(slices.Clone(r.Ingredients), mealie.Ingredient{Display: as, Referenced: &mealie.Ref{ID: id}})
	return r
}

func (h *home) planned() []string {
	var out []string
	for _, e := range h.entries {
		if e.RecipeID != "" {
			out = append(out, e.RecipeID)
		}
	}
	return out
}

func TestTheChatAddsNothingThatIsKeptOut(t *testing.T) {
	for out, foods := range map[string]string{
		"fish": "cod|salmon|fish sauce", "seafood": "shrimp", "milk": "butter|cheddar", "gluten": "flour", "tree nuts": "almonds",
		"eggs": "mayonnaise", "nuts": "pesto|almond butter", "pork": "bacon", "dairy": "parmesan", "peanuts": "peanut butter", "shellfish": "shrimp",
		"meat": "bacon", "tofu": "silken tofu", "soy": "tofu", "mustard": "Dijon mustard",
	} {
		for _, food := range strings.Split(foods, "|") {
			for _, st := range []plan.Settings{{Allergies: out}, {KeepOut: out}, {PreferNot: out}} {
				c, sent := soup(), [][]modelhub.Message{}
				c.body.Chat = []CookTurn{{You: true, Text: "What would make it richer?"}}
				a := said("Try this.", addFood(food))
				turn, err := c.reply(context.Background(), st, 1, says(&sent, a, a, a))
				if allowed := st.PreferNot != ""; err != nil || (turn.Offer != nil) != allowed || !strings.Contains(sent[0][0].Content, out) {
					t.Errorf("%s for %+v: %+v %v", food, st, turn, err)
				}
			}
		}
	}
	for out, food := range map[string]string{"milk": "coconut milk", "gluten": "rice flour", "eggs": "eggplant"} {
		c, sent := soup(), [][]modelhub.Message{}
		c.body.Chat = []CookTurn{{You: true, Text: "What would make it richer?"}}
		if turn, err := c.reply(context.Background(), plan.Settings{Allergies: out}, 1, says(&sent, said("Try this.", addFood(food)))); err != nil || turn.Offer == nil {
			t.Errorf("%s has no %s: %+v %v", food, out, turn, err)
		}
	}
}

func TestTheChatDoesNotSpeakOfItEither(t *testing.T) {
	ask := func(st plan.Settings, answers ...string) (CookTurn, int) {
		c, sent := soup(), [][]modelhub.Message{}
		c.body.Chat = []CookTurn{{You: true, Text: "What goes with it?"}}
		turn, err := c.reply(context.Background(), st, 1, says(&sent, answers...))
		if err != nil {
			t.Error(err)
		}
		return turn, len(sent)
	}
	bad := said("Crumble some feta over it.", "")
	if turn, n := ask(plan.Settings{Allergies: "milk"}, bad, said("Toasted seeds.", "")); turn.Text != "Toasted seeds." || n != 2 {
		t.Error(turn, n)
	}
	if turn, _ := ask(plan.Settings{Allergies: "milk"}, bad, bad, bad); !strings.Contains(turn.Text, "But don't use feta: that has milk, which is an allergy here.") {
		t.Error(turn)
	}
	if turn, _ := ask(plan.Settings{KeepOut: "milk"}, bad, bad, bad); !strings.HasSuffix(turn.Text, "But feta is something you don't use.") {
		t.Error(turn)
	}
	if turn, n := ask(plan.Settings{PreferNot: "milk"}, bad); turn.Text != "Crumble some feta over it." || n != 1 {
		t.Error(turn, n)
	}
}

func TestSwapsGoByTheStrength(t *testing.T) {
	first := func(st plan.Settings) (string, string) {
		c := evalCooking("no cream, dairy kept out", "")
		var all []string
		for _, r := range c.ready(st, "I'm out of cream", "") {
			all = append(all, r.parts[0].food)
		}
		return strings.Join(all, ","), strings.Join(bare().facts(st, "no butter for the cream"), " ")
	}
	if got, _ := first(plan.Settings{}); got != "coconut milk,plain yogurt,milk" {
		t.Error(got)
	}
	for _, st := range []plan.Settings{{Allergies: "milk"}, {KeepOut: "milk"}} {
		if got, facts := first(st); got != "coconut milk" || strings.Contains(facts, "yogurt") {
			t.Error(got, facts)
		}
	}
	if got, facts := first(plan.Settings{PreferNot: "coconut milk"}); got != "plain yogurt,milk,coconut milk" || strings.Index(facts, "yogurt") > strings.Index(facts, "coconut") {
		t.Error("those come last:", got, facts)
	}
	// What somebody says in the conversation counts too, and goes on counting.
	c := evalCooking("no cream, dairy kept out", "")
	c.body.Chat = []CookTurn{{You: true, Text: "My son can't have dairy"}, {Text: "Ok."}, {You: true, Text: "What can I use instead of the cream?"}}
	if list := c.readyNow(plan.Settings{}, c.body.Chat, 2); len(list) != 1 || list[0].parts[0].food != "coconut milk" {
		t.Errorf("%+v", list)
	}
	var sent [][]modelhub.Message
	a := said("Stir something in.", addFood("yogurt"))
	if turn, err := c.reply(context.Background(), plan.Settings{}, 1, says(&sent, a, a, a)); err != nil || turn.Offer != nil && strings.Contains(swapList(turn.Offer.Swaps), "yogurt") {
		t.Errorf("%+v %v", turn, err)
	}
}

func TestAllergyQuestionsStartWithWhatIsLookedUp(t *testing.T) {
	butter := func() *cooking {
		return &cooking{meal: CookMeal{Scale: 1}, recipe: evalRecipe("Mash", []string{"2|pound|potatoes", "4|tablespoon|butter"}, "Mash.")}
	}
	for q, want := range map[string]string{
		"Is this ok for a dairy allergy?":           "Butter usually has milk.",
		"My son can't have dairy, can he eat this?": "Butter usually has milk.",
		"Is there milk in this?":                    "Butter usually has milk.",
		"She is allergic to mustard, is it ok?":     "I can't check mustard: read the labels.",
	} {
		for _, wrong := range []string{"Yes, that's fine! Enjoy it warm.", "There is no dairy in it. Enjoy it warm.", "It is safe for him to eat. Enjoy it warm."} {
			c, sent := butter(), [][]modelhub.Message{}
			c.body.Chat = []CookTurn{{You: true, Text: q}}
			turn, err := c.reply(context.Background(), plan.Defaults(), 0, says(&sent, said(wrong, "")))
			if err != nil || !strings.HasPrefix(turn.Text, want) || !strings.HasSuffix(turn.Text, "Enjoy it warm.") || strings.Contains(turn.Text, "fine") || strings.Contains(turn.Text, "no dairy") || strings.Contains(turn.Text, "safe") {
				t.Errorf("%s: %q %v", q, turn.Text, err)
			}
			if !strings.Contains(turn.Text, "read the labels") {
				t.Error("no labels:", turn.Text)
			}
		}
	}
	// It doesn't take the model.
	c := butter()
	c.body.Chat = []CookTurn{{You: true, Text: "Is there milk in this?"}}
	down := func(context.Context, []modelhub.Message, map[string]any) (string, error) {
		return "", errors.New("down")
	}
	if turn, err := c.reply(context.Background(), plan.Defaults(), 0, down); err != nil || !strings.HasPrefix(turn.Text, "Butter usually has milk.") {
		t.Error(turn, err)
	}
}

func TestTheChatLooksIntoRecipesInTheRecipe(t *testing.T) {
	f, h := withHome(t)
	ctx := context.Background()
	h.recipes["sauce"] = dish("sauce", "1", "yogurt", "cilantro")
	h.recipes["Bowl"] = uses(dish("Bowl", "1", "rice", "chicken"), "sauce", "1 green sauce")
	h.recipes["Lost"] = uses(dish("Lost", "1", "rice", "chicken"), "gone", "1 red sauce")
	h.recipes["Loop"] = uses(dish("Loop", "1", "rice"), "Loop", "1 loop")
	answer := func(id, q string) CookTurn {
		m := CookMeal{Date: "2026-12-20", Meal: MealNow, RecipeID: id}
		if err := f.p.Ask(ctx, m, q); err != nil {
			t.Fatal(err)
		}
		var sent [][]modelhub.Message
		if err := f.p.answerWith(ctx, m, 0, says(&sent, said("Yes, it's safe.", ""))); err != nil {
			t.Fatal(err)
		}
		if id == "Bowl" && !strings.Contains(sent[0][0].Content, "Ingredient 3 is a recipe of its own, with: yogurt, cilantro.") {
			t.Error(sent[0][0].Content)
		}
		v, err := f.p.Cook(ctx, m)
		if err != nil {
			t.Fatal(err)
		}
		return v.Chat[len(v.Chat)-1]
	}
	if x := answer("Bowl", "Is this ok for a dairy allergy?"); !strings.HasPrefix(x.Text, "Yogurt (in the sauce) usually has milk.") {
		t.Error(x.Text)
	}
	for id, sauce := range map[string]string{"Lost": "1 red sauce", "Loop": "1 loop"} {
		if x := answer(id, "Is this ok for a dairy allergy?"); !strings.HasPrefix(x.Text, "I can't see what is in the "+sauce+". Nothing else here") {
			t.Error(x.Text)
		}
	}
	// On the page, with an allergy in the settings.
	f.p.Defaults.Allergies = "milk"
	for id, want := range map[string]string{"Bowl": "yogurt (in the sauce)", "Lost": "can't be checked for milk"} {
		v, err := f.p.Cook(ctx, CookMeal{Date: "2026-12-20", Meal: MealNow, RecipeID: id})
		if err != nil || len(v.Warn) != 1 || !strings.Contains(v.Warn[0], want) || !strings.Contains(v.Labels, "read every label") {
			t.Errorf("%s: %+v %q %v", id, v.Warn, v.Labels, err)
		}
		r, err := f.p.Recipe(ctx, id)
		if err != nil || !slices.Equal(r.Warn, v.Warn) || r.Labels != v.Labels {
			t.Errorf("%s: %+v %v", id, r.Warn, err)
		}
	}
	// Without the sauce, what is in it doesn't matter.
	m := CookMeal{Date: "2026-12-20", Meal: MealNow, RecipeID: "Bowl"}
	if err := f.p.changeCooking(ctx, m, func(c *cooking) error {
		c.body.Now = c.now()
		c.body.Now.Lines = c.body.Now.Lines[:2]
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if v, err := f.p.Cook(ctx, m); err != nil || len(v.Warn) != 0 {
		t.Errorf("%+v %v", v.Warn, err)
	}
}

func TestDraftsGoByEachStrength(t *testing.T) {
	for _, byModel := range []bool{false, true} {
		for name, c := range map[string]struct {
			st   func(*plan.Settings)
			gone []string
		}{
			"allergy":   {func(s *plan.Settings) { s.Allergies = "fish" }, []string{"Salmon bowls", "Cod tacos", "Sauced"}},
			"don't use": {func(s *plan.Settings) { s.KeepOut = "fish, tofu" }, []string{"Salmon bowls", "Cod tacos", "Sauced", "Tofu noodles"}},
		} {
			f, h := withHome(t)
			h.recipes["fish sauce mix"] = dish("fish sauce mix", "1", "fish sauce", "lime")
			h.recipes["Sauced"] = uses(dish("Sauced", "1", "chicken", "rice"), "fish sauce mix", "1 dressing")
			f.p.Defaults.Targets = "fish>=2 dinners"
			c.st(&f.p.Defaults)
			h.ask(1, "Cod tacos")
			if byModel {
				f.connect(t, "model-hub")
				h.model = modelWeek
			}
			d := draft(t, f)
			for _, x := range h.planned() {
				if slices.Contains(c.gone, x) {
					t.Errorf("%s: planned %s", name, x)
				}
			}
			if d.ByModel != byModel || len(h.planned()) == 0 {
				t.Errorf("%s: %+v", name, d)
			}
			if x := h.tasks[1]; x["done"] == true || !strings.Contains(x["description"].(string), "Cod tacos isn&#39;t planned: it has cod") {
				t.Errorf("%s: %v", name, x)
			}
			if byModel && (strings.Contains(h.prompt, ". Cod tacos (") || !strings.Contains(h.prompt, "any fish, such as salmon and cod")) {
				t.Errorf("%s: %s", name, h.prompt)
			}
		}
	}
	f, h := withHome(t)
	f.connect(t, "model-hub")
	h.model = modelWeek
	f.p.Defaults.PreferNot = "gluten"
	h.ask(1, "Burgers")
	draft(t, f)
	if !slices.Contains(h.planned(), "Burgers") || !strings.Contains(h.prompt, "would rather avoid: gluten") || !strings.Contains(h.prompt, "has what they'd rather avoid: gluten") {
		t.Error("asked for, and allowed:", h.planned())
	}
}

func TestAMealThatIsPlannedAlready(t *testing.T) {
	f, h := withHome(t)
	ctx := context.Background()
	h.ask(1, "Cod tacos on Monday")
	draft(t, f)
	h.next++
	h.entries[h.next] = mealie.Entry{ID: h.next, Date: "2027-01-09", Type: "dinner", RecipeID: "x"} // another week
	if h.at("2026-12-21", "dinner") != "Cod tacos" {
		t.Fatal(h.at("2026-12-21", "dinner"))
	}
	f.p.Defaults.Allergies = "fish"
	v, err := f.p.View(ctx, testWeek)
	if err != nil {
		t.Fatal(err)
	}
	if m := v.Days[1].Dinner; len(m.Warn) != 1 || !strings.Contains(m.Warn[0], "On your allergy list: fish. This has it, by name: cod.") {
		t.Errorf("%+v", m)
	}
	// People may plan it all the same; it's their entry then, and stays.
	date, slot := "2026-12-22", "tue-dinner"
	if h.at(date, "dinner") == "Salmon bowls" {
		date, slot = "2026-12-23", "wed-dinner"
	}
	if err := f.p.SetMeal(ctx, testWeek, slot, "Salmon bowls", ""); err != nil {
		t.Fatal(err)
	}
	draft(t, f)
	if h.at(date, "dinner") != "Salmon bowls" {
		t.Error("a person's own meal was replaced")
	}
	if h.at("2026-12-21", "dinner") == "Cod tacos" {
		t.Error("a new draft plans it again, as somebody asked for it once")
	}
	all, _, err := f.p.Choices(ctx, testWeek, "fri-dinner")
	if err != nil {
		t.Fatal(err)
	}
	if last := all[len(all)-1]; !strings.Contains(last.KeptOut, "fish is on your allergy list") || all[0].KeptOut != "" {
		t.Errorf("%+v", last)
	}
	b, err := f.p.Board(ctx, testWeek, time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, m := range b.Meals {
		if len(m.Warnings) > 0 {
			n++
			if m.Name != "Salmon bowls" {
				t.Errorf("%+v", m)
			}
		}
	}
	if x, err := f.p.BoardRecipe(ctx, "Salmon bowls", "", ""); n != 1 || err != nil || len(x.Warnings) != 2 {
		t.Errorf("%d %+v %v", n, x, err)
	}
	cards, err := f.p.FindRecipes(ctx, "cod")
	if err != nil || len(cards) != 1 || cards[0].KeptOut == "" {
		t.Errorf("%+v %v", cards, err)
	}
}

func TestAChangeKeepsItOut(t *testing.T) {
	for _, st := range []plan.Settings{{Allergies: "legume, soy"}, {KeepOut: "tofu"}, {PreferNot: "tofu"}} {
		f, h := changing(t)
		f.p.Defaults.Allergies, f.p.Defaults.KeepOut, f.p.Defaults.PreferNot = st.Allergies, st.KeepOut, st.PreferNot
		reply := ""
		h.turns = func(msgs []modelhub.Message) modelhub.Message {
			switch last := msgs[len(msgs)-1]; {
			case last.Role == "user":
				return calls("", "search_recipes", `{"meal":"tue-dinner","text":"tofu"}`)
			case last.ToolName == "search_recipes":
				return calls("", "change_meal", `{"meal":"tue-dinner","recipe":`+number(t, last.Content, "Tofu noodles")+`}`)
			default:
				reply = last.Content
				return calls("Done.")
			}
		}
		x, err := f.p.ProposeChange(context.Background(), aWeek, "tofu on Tuesday", before, nil)
		if err != nil {
			t.Fatal(err)
		}
		if allowed := st.PreferNot != ""; (len(x.Changes) == 1) != allowed || !allowed && !strings.Contains(reply, "Tofu noodles can't be planned: it has tofu") {
			t.Errorf("%+v: %+v %q", st, x, reply)
		}
	}
}

func TestVersionsBringInNothingThatIsKeptOut(t *testing.T) {
	for word, food := range map[string]string{"fish": "fish sauce", "milk": "butter", "gluten": "flour", "tofu": "tofu"} {
		for _, st := range []plan.Settings{{Allergies: word}, {KeepOut: word}, {PreferNot: word}} {
			j := versionJob{kind: Simpler, recipe: stew(), settings: st, keep: []keepLine{{1, "beef"}}}
			v := Rewrite{Minutes: 20, Steps: []string{"Brown the beef and onion with the " + food + "."},
				Lines: []VersionLine{{From: 0, Quantity: 1, Food: "beef"}, {From: 1, Quantity: 1, Food: "onion"}, {From: -1, Quantity: 1, Food: food}}}
			bad := strings.Join(j.check(v), "; ")
			if refused := strings.Contains(bad, word); refused != (st.PreferNot == "") {
				t.Errorf("%s for %+v: %s", food, st, bad)
			}
			if !strings.Contains(j.prompt(), word) {
				t.Errorf("the model isn't told of %s", word)
			}
		}
	}
	// One that was written before the settings changed says so.
	f, _ := versioning(t)
	ctx := context.Background()
	if _, err := f.p.MakeVersions(ctx, aWeek, "mon-dinner", Simpler); err != nil {
		t.Fatal(err)
	}
	f.p.Defaults.Allergies = "potato"
	all, _ := f.p.Store.Versions(ctx)
	if v, err := f.p.Version(ctx, all[0].ID); err != nil || len(v.Warn) != 1 || !strings.Contains(v.Warn[0], "potato") || v.Labels == "" {
		t.Errorf("%+v %v", v, err)
	}
}

func TestNewRecipesGoByEachStrength(t *testing.T) {
	for name, c := range map[string]struct {
		st   plan.Settings
		want string // imported
		kept bool
	}{
		"by the title":      {plan.Settings{Allergies: "soy"}, "/good", true},
		"don't use":         {plan.Settings{KeepOut: "tofu"}, "/good", true},
		"by its foods":      {plan.Settings{Allergies: "fish"}, "/tofu /good", false}, // what the feed says shows no fish
		"rather not, later": {plan.Settings{PreferNot: "tofu"}, "/good", true},
	} {
		f, h := withHome(t)
		item := func(title, slug string) string {
			return fmt.Sprintf("<item><title>%s</title><link>%s/%s</link><description>Good.</description></item>", title, h.url, slug)
		}
		h.feed = "<rss><channel>" + item("Crispy Tofu Bowls", "tofu") + item("Sheet Pan Supper", "good") + "</channel></rss>"
		d := &f.p.Defaults
		d.MaxSuggestions, d.Feeds, d.Allergies, d.KeepOut, d.PreferNot = 1, h.url+"/feed/", c.st.Allergies, c.st.KeepOut, c.st.PreferNot
		if err := f.p.suggest(context.Background(), testWeek); err != nil {
			t.Fatal(err)
		}
		if got := strings.ReplaceAll(strings.Join(h.imports, " "), h.url, ""); got != c.want {
			t.Errorf("%s: imported %q", name, got)
		}
		if _, ok := h.recipes["good"]; ok != c.kept { // the import has salmon in it
			t.Errorf("%s: kept %v", name, ok)
		}
	}
}

func TestTheGroceryListSaysWhereToReadLabels(t *testing.T) {
	f, l := withList(t)
	ctx := context.Background()
	l.foods = map[string]float64{"bread": 1, "carrot": 1}
	products := map[string][]string{"bread": {"Walnut Bread", "Kroger Bread"}, "carrot": {"Carrot"}}
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/token") {
			w.Write([]byte(`{"access_token": "t", "expires_in": 1800}`))
			return
		}
		data := []any{}
		for i, n := range products[r.URL.Query().Get("filter.term")] {
			data = append(data, obj{"description": n, "categories": []string{"Food"}, "items": []obj{{"size": "1 each", "price": obj{"regular": 0.5 + float64(i)}, "fulfillment": obj{"instore": true}}}})
		}
		json.NewEncoder(w).Encode(obj{"data": data})
	}))
	t.Cleanup(shop.Close)
	f.p.KrogerURL = shop.URL
	f.connect(t, "kroger")
	sealed, _ := f.p.Keys.Seal(ConnectionContext("kroger"), "id\nsecret")
	if err := errors.Join(f.p.Store.SetConnection(ctx, "kroger", sealed), f.p.Store.SetShop(ctx, store.Shop{LocationID: "70600001", Name: "Shop"})); err != nil {
		t.Fatal(err)
	}
	f.p.Defaults = plan.Defaults()
	f.p.Defaults.Allergies = "gluten"
	run(t, f)
	notes := map[string]bool{}
	for _, x := range l.tasks {
		title, _, _ := strings.Cut(x["title"].(string), ",")
		notes[title] = strings.Contains(x["description"].(string), "Allergy: this has or can have gluten. Read the label.")
	}
	if !maps.Equal(notes, map[string]bool{"Bread": true, "Carrots": false}) {
		t.Error(notes)
	}
	// Of two products, not the one that brings something in.
	s, err := f.p.shelves(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		st   plan.Settings
		want string
	}{{plan.Settings{Allergies: "tree nut"}, "B"}, {plan.Settings{KeepOut: "walnut"}, "B"}, {plan.Settings{PreferNot: "walnut"}, "B"}, {plan.Settings{}, "Walnut A"}} {
		s.keep = c.st.FoodRules()
		if got := s.suits("bread", nil); len(got) != 0 {
			t.Error(got)
		}
		var names []string
		for _, x := range s.suits("bread", productsOf("Walnut A", "B")) {
			names = append(names, x.Name)
		}
		if names[0] != c.want {
			t.Errorf("%+v: %v", c.st, names)
		}
	}
}

func productsOf(names ...string) (out []kroger.Product) {
	for _, n := range names {
		out = append(out, kroger.Product{Name: n})
	}
	return out
}

func TestWhatIsEasyToSwapIsSaid(t *testing.T) {
	f, h := withHome(t)
	ctx := context.Background()
	h.recipes["Bowl"] = dish("Bowl", "1", "rice", "soy sauce", "flour")
	f.p.Defaults.PreferNot = "gluten"
	v, err := f.p.Cook(ctx, CookMeal{Date: "2026-12-20", Meal: MealNow, RecipeID: "Bowl"})
	if err != nil || len(v.Warn) != 0 || v.Labels != "" || len(v.Rather) != 2 || !strings.Contains(v.Rather[0], "You'd rather avoid gluten, and this has it: soy sauce, flour.") ||
		!strings.Contains(v.Rather[1], "Easy to swap: tamari for the soy sauce.") {
		t.Errorf("%+v %v", v, err)
	}
}
