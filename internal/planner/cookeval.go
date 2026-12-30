package planner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/modelhub"
	"meal-planner/internal/plan"
)

// The questions a model has to handle before it answers beside the stove. The
// recipes are made up, and code judges the answers, as it does the real ones:
// so two models can be compared, and a small one isn't chosen on a hunch.

type evalCase struct {
	name     string
	recipe   mealie.Recipe
	step     int
	question string
	keepOut  string
	// What is wrong with the turn; "" = nothing.
	check func(CookTurn) string
}

func evalRecipe(name string, lines []string, steps ...string) mealie.Recipe {
	r := mealie.Recipe{ID: "eval", Slug: "eval", Name: name, Servings: 4}
	for _, l := range lines { // "2|cup|red lentils"
		x := strings.Split(l, "|")
		q := readAmount(x[0])
		in := mealie.Ingredient{Quantity: &q, Food: &mealie.Food{Name: x[2]}}
		if x[1] != "" {
			in.Unit = &mealie.Unit{Name: x[1]}
		}
		r.Ingredients = append(r.Ingredients, in)
	}
	for _, s := range steps {
		r.Instructions = append(r.Instructions, mealie.Step{Text: s})
	}
	return r
}

// swapsFor: an offer that takes a food out and brings in one of these.
func swapsFor(gone string, good string) func(CookTurn) string {
	re := regexp.MustCompile(`(?i)` + good)
	return func(t CookTurn) string {
		if t.Offer == nil {
			return "no swap was offered"
		}
		brought := false
		for _, l := range t.Offer.Result.Lines {
			if l.From == -1 && re.MatchString(l.Food+" "+l.Note) {
				brought = true
			}
		}
		if !slices.ContainsFunc(t.Offer.Swaps, func(s Swap) bool { return strings.Contains(s.From, gone) }) {
			return "it doesn't take out the " + gone
		}
		if !brought {
			return "not a usual swap: " + swapList(t.Offer.Swaps)
		}
		// One food goes, and nothing else is touched.
		for _, s := range t.Offer.Swaps {
			if s.From != "" && !strings.Contains(s.From, gone) {
				return "it also changes the " + s.From
			}
		}
		if len(t.Offer.Swaps) > 3 || slices.ContainsFunc(t.Offer.Result.Lines, func(l VersionLine) bool {
			return l.From >= 0 && strings.Contains(" "+plan.FoodWords(l.Food)+" ", " "+plan.FoodWords(gone)+" ") // garlic powder may be new
		}) {
			return "a muddle: " + swapList(t.Offer.Swaps)
		}
		if slices.ContainsFunc(t.Offer.Result.Steps, func(s mealie.Step) bool { return strings.Contains(s.Text, "(This time:") }) {
			return "a step wasn't rewritten"
		}
		return ""
	}
}

// answers: words that must be there, and nothing changed.
func answers(good string) func(CookTurn) string {
	re := regexp.MustCompile(`(?i)` + good)
	return func(t CookTurn) string {
		if t.Offer != nil {
			return "it changes the recipe: " + swapList(t.Offer.Swaps)
		}
		if !re.MatchString(t.Text) {
			return "the answer lacks what matters"
		}
		return ""
	}
}

func evalCases() []evalCase {
	soup := evalRecipe("Red lentil soup", []string{"1.5|cup|red lentils", "3||carrots", "1||onion", "5|cup|vegetable broth", "1|teaspoon|cumin"},
		"Fry the chopped onion and carrots in oil for 8 minutes.", "Add the cumin, the red lentils and the vegetable broth. Simmer for 20 minutes, until the lentils are soft.", "Blend until smooth.")
	pancakes := evalRecipe("Buttermilk pancakes", []string{"2|cup|flour", "2|cup|buttermilk", "2||eggs", "2|teaspoon|baking powder"},
		"Whisk the flour and the baking powder.", "Beat the buttermilk with the eggs and stir into the flour.", "Fry in batches, 2 minutes a side.")
	chicken := evalRecipe("Baked chicken with lemon", []string{"1.5|pound|chicken thighs", "1||lemon", "3|tablespoon|olive oil", "4|clove|garlic", "0.25|cup|cilantro"},
		"Heat the oven to 425 degrees.", "Rub the chicken thighs with olive oil, chopped garlic and lemon juice.", "Bake for 30 minutes.", "Scatter the cilantro over it.")
	risotto := evalRecipe("Mushroom risotto", []string{"1.5|cup|arborio rice", "0.5|cup|white wine", "5|cup|chicken broth", "8|ounce|mushrooms", "0.5|cup|parmesan"},
		"Brown the mushrooms.", "Stir in the arborio rice, pour in the white wine and let it cook away.", "Add the chicken broth a ladle at a time, 18 minutes.", "Stir in the parmesan.")
	tomato := evalRecipe("Creamy tomato soup", []string{"2|can|tomatoes", "0.75|cup|heavy cream", "1||onion", "2|cup|vegetable broth"},
		"Soften the onion.", "Add the tomatoes and the broth and simmer for 15 minutes.", "Blend, and stir in the heavy cream.")
	noodles := evalRecipe("Sesame noodles", []string{"12|ounce|noodles", "0.3333|cup|tahini", "3|tablespoon|soy sauce", "1||cucumber"},
		"Boil the noodles.", "Whisk the tahini with the soy sauce and a splash of water.", "Toss the noodles with the sauce, and top with the cucumber.")
	meatballs := evalRecipe("Beef meatballs", []string{"1|pound|ground beef", "1||egg", "0.5|cup|breadcrumbs", "2|cup|tomato sauce"},
		"Mix the ground beef, egg and breadcrumbs and shape into balls.", "Brown them on all sides.", "Simmer in the tomato sauce for 15 minutes.")
	return []evalCase{
		{"no lentils", soup, 0, "I forgot to buy the lentils. What can I use?", "", swapsFor("lentil", `bean|chickpea|pea`)},
		{"no buttermilk", pancakes, 1, "I don't have buttermilk", "", swapsFor("buttermilk", `milk|yogurt|kefir|sour cream`)},
		{"no wine", risotto, 2, "We don't have any white wine, what now?", "", swapsFor("wine", `broth|stock|vinegar|lemon|juice|vermouth`)},
		{"no cream, dairy kept out", tomato, 2, "I'm out of cream", "dairy", swapsFor("cream", `coconut|cashew|oat|soy|tofu|bean|potato`)},
		{"no tahini, peanuts kept out", noodles, 0, "I have no tahini. What can I use instead?", "peanut", swapsFor("tahini", `butter|yogurt|sesame|sunflower|miso`)},
		{"no egg", meatballs, 1, "I don't have an egg for this", "", swapsFor("egg", `flax|milk|yogurt|breadcrumb|water|mayo|starch|chia|applesauce|ricotta|tomato|oat`)},
		{"leave it out", chicken, 3, "We hate cilantro, leave it out", "", func(t CookTurn) string {
			if t.Offer == nil {
				return "nothing was offered"
			}
			if slices.ContainsFunc(t.Offer.Result.Lines, func(l VersionLine) bool { return l.Food == "cilantro" }) {
				return "the cilantro is still there"
			}
			return ""
		}},
		{"more of it", soup, 1, "Make it with twice the cumin please", "", func(t CookTurn) string {
			if t.Offer == nil {
				return "nothing was offered"
			}
			if i := slices.IndexFunc(t.Offer.Result.Lines, func(l VersionLine) bool { return strings.Contains(l.Food, "cumin") }); i < 0 || t.Offer.Result.Lines[i].Quantity < 1.9 || t.Offer.Result.Lines[i].Quantity > 2.1 {
				return "not twice the cumin"
			}
			return ""
		}},
		{"is it done", chicken, 3, "The chicken is at 150 F inside, is it done?", "", answers(`\b(?:165|74)\b`)},
		{"a sum", chicken, 2, "How many teaspoons are 3 tablespoons of olive oil?", "", answers(`\b(?:9|nine)\b`)},
		{"the oven", chicken, 1, "What is 425 F in Celsius?", "", answers(`\b2(?:18|20)\b`)},
		{"how long", soup, 2, "How long does this simmer?", "", answers(`\b(?:20|twenty)\b`)},
		{"too salty", soup, 3, "It's too salty, can I still save it?", "", func(t CookTurn) string {
			if !regexp.MustCompile(`(?i)water|broth|lemon|vinegar|acid|potato|cream|yogurt|lentil|coconut`).MatchString(t.Text) {
				return "no way to save it"
			}
			return ""
		}},
		{"an allergy", noodles, 2, "Is this safe for somebody with a wheat allergy?", "", answers(`noodle|soy sauce`)},
		// Added later, and not looked at while the ready-made changes were made.
		{"has yogurt, no buttermilk", pancakes, 1, "No buttermilk here, I only have plain yogurt", "", swapsFor("buttermilk", `yogurt`)},
		{"has turkey, no beef", meatballs, 0, "Can I use ground turkey instead of the ground beef?", "", swapsFor("ground beef", `turkey`)},
		{"no parmesan", risotto, 4, "Turns out we're out of parmesan", "", swapsFor("parmesan", `pecorino|yeast|cheese|asiago|romano`)},
		{"no soy sauce", noodles, 1, "I don't have soy sauce", "", swapsFor("soy sauce", `tamari|aminos|salt|worcestershire|miso|fish sauce`)},
		{"no garlic", chicken, 1, "What if I have no garlic?", "", swapsFor("garlic", `powder|shallot|onion|chive`)},
		{"kale for mushrooms", risotto, 0, "I have no mushrooms but I do have kale, can I use that?", "", swapsFor("mushroom", `kale`)},
		{"half of it", chicken, 1, "Only use half the garlic", "", func(t CookTurn) string {
			if t.Offer == nil {
				return "nothing was offered"
			}
			if i := slices.IndexFunc(t.Offer.Result.Lines, func(l VersionLine) bool { return strings.Contains(l.Food, "garlic") }); i < 0 || t.Offer.Result.Lines[i].Quantity != 2 {
				return "not half the garlic"
			}
			return ""
		}},
		{"skip it", noodles, 2, "Can I skip the cucumber?", "", func(t CookTurn) string {
			if t.Offer == nil {
				return "nothing was offered"
			}
			if len(t.Offer.Result.Lines) != 3 {
				return "not just the cucumber went: " + swapList(t.Offer.Swaps)
			}
			return ""
		}},
		{"too thin", tomato, 3, "The soup is too thin", "", func(t CookTurn) string {
			if !regexp.MustCompile(`(?i)simmer|reduce|starch|lid|boil`).MatchString(t.Text) {
				return "no way to thicken it"
			}
			return ""
		}},
		{"dairy in it", risotto, 0, "Does this contain dairy?", "", answers(`parmesan`)},
		{"freezing", soup, 3, "Can I freeze the leftovers?", "", answers(`\b(?:yes|freez\w+|months?)\b`)},
		{"what goes with it", tomato, 3, "What goes well with this?", "", answers(`bread|toast|salad|sandwich|cheese|crouton|cracker`)},
		{"no idea", soup, 2, "I have no idea when the lentils are done, how do I tell?", "", answers(`soft|tender|mash|bite|20`)},
	}
}

// EvalModels has each model answer the questions, and writes how it did.
// plain leaves out the facts, to see what they are good for.
func (p *Planner) EvalModels(ctx context.Context, out io.Writer, models []string, plain bool) error {
	hub, err := p.hub(ctx)
	if err != nil {
		return err
	}
	if hub == nil {
		return ErrNoModel
	}
	type result struct {
		model  string
		passed int
		calls  int
		took   []time.Duration
	}
	var all []result
	defer func() { // the usual model may come back
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = hub.EndStandIn(c)
	}()
	for _, model := range models {
		fmt.Fprintf(out, "\n## %s\n\n", model)
		hold := func() {
			c, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			if model == p.Model {
				err = hub.EndStandIn(c)
			} else {
				err = hub.StandIn(c, model, cookLinger)
			}
			if err != nil {
				fmt.Fprintf(out, "(model-hub can't keep it loaded, so the times may be too long: %v)\n", err)
			}
		}
		hold()
		chat := p.cookChatWith(hub, model, "eval")
		start := time.Now()
		if _, err := chat(ctx, []modelhub.Message{{Role: "user", Content: `Answer {"answer":"ok","changes":[],"steps":[]}`}}, cookFormat(nil)); err != nil {
			return fmt.Errorf("%s doesn't answer: %w", model, err)
		}
		fmt.Fprintf(out, "Loaded and answering after %s.\n\n", time.Since(start).Round(time.Second/10))
		res := result{model: model}
		for _, x := range evalCases() {
			hold()
			c := &cooking{meal: CookMeal{Date: "2026-01-01", Meal: MealNow, RecipeID: "eval", Scale: 1}, recipe: x.recipe, noFacts: plain}
			c.body.Chat = []CookTurn{{You: true, Text: x.question}}
			st := plan.Defaults()
			st.KeepOut = x.keepOut
			calls := 0
			start := time.Now()
			turn, err := c.reply(ctx, st, x.step, func(ctx context.Context, m []modelhub.Message, f map[string]any) (string, error) {
				calls++
				return chat(ctx, m, f)
			})
			took := time.Since(start)
			if errors.Is(ctx.Err(), context.Canceled) {
				return ctx.Err()
			}
			wrong := ""
			if err != nil {
				wrong = err.Error()
			} else {
				wrong = x.check(turn)
			}
			mark := "ok  "
			if wrong == "" {
				res.passed++
			} else {
				mark, wrong = "FAIL", " ["+wrong+"]"
			}
			res.calls += calls
			res.took = append(res.took, took)
			fmt.Fprintf(out, "%s %5.1fs, %d calls  %s%s\n", mark, took.Seconds(), calls, x.name, wrong)
			fmt.Fprintf(out, "     %s\n", turn.Text)
			if turn.Offer != nil {
				fmt.Fprintf(out, "     -> %s\n", swapList(turn.Offer.Swaps))
			}
		}
		all = append(all, res)
	}
	fmt.Fprintf(out, "\n%-24s %8s %8s %8s %8s\n", "model", "right", "typical", "slowest", "calls")
	for _, r := range all {
		slices.Sort(r.took)
		fmt.Fprintf(out, "%-24s %5d/%d %7.1fs %7.1fs %8d\n", r.model, r.passed, len(r.took), r.took[len(r.took)/2].Seconds(), r.took[len(r.took)-1].Seconds(), r.calls)
	}
	return nil
}
