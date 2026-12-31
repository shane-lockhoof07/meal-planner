package plan

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func rule(word string, s Strength) *FoodRules {
	switch s {
	case Allergy:
		return Settings{Allergies: word}.FoodRules()
	case DontUse:
		return Settings{KeepOut: word}.FoodRules()
	}
	return Settings{PreferNot: word}.FoodRules()
}

func TestGroupsHaveTheirFoods(t *testing.T) {
	for word, foods := range map[string]string{
		"fish":       "cod|salmon fillet|fish sauce|anchovy paste|Worcestershire sauce|surimi|tuna|bonito flakes",
		"seafood":    "shrimp|cod|oyster sauce",
		"shellfish":  "shrimp|king prawns|clam juice|squid|oyster sauce",
		"milk":       "butter|cheddar|parmesan|whey powder|half-and-half|crème fraîche|pesto|ghee|cream cheese|whole milk|ice cream|goat cheese|buttermilk",
		"dairy":      "butter|cheddar|parmesan",
		"lactose":    "butter|milk",
		"gluten":     "flour|all-purpose flour|spaghetti|soy sauce|teriyaki sauce|panko|barley|egg noodles|flour tortillas|couscous|seitan|naan|beer",
		"no gluten":  "flour",
		"wheat":      "flour|whole-wheat bread",
		"tree nuts":  "almonds|almond milk|walnuts|pesto|cashew butter|marzipan|pine nuts",
		"nuts":       "pesto|almond butter|peanuts|satay sauce|mixed nuts",
		"peanuts":    "peanut butter|satay sauce|peanut oil",
		"eggs":       "mayonnaise|egg|egg whites|aioli|egg noodles|meringue",
		"soy":        "soy sauce|firm tofu|edamame|miso paste|tempeh|soy milk|tamari|teriyaki sauce",
		"sesame":     "tahini|sesame oil|hummus|za'atar",
		"pork":       "bacon|ham|prosciutto|chorizo|pork shoulder|Italian sausage|pancetta",
		"meat":       "bacon|chicken broth|ground beef|gelatin|cod",
		"red meat":   "bacon|beef broth|lamb",
		"cheese":     "cheddar|feta|parmesan",
		"mushrooms":  "shiitake|portobello caps|mushroom broth",
		"alcohol":    "white wine|mirin|beer",
		"tofu":       "tofu|silken tofu",
		"mustard":    "Dijon mustard|mustard seeds",
		"cilantro":   "fresh cilantro",
		"peas":       "frozen peas",
		"strawberry": "strawberries",
		"butter":     "unsalted butter",
	} {
		for _, s := range []Strength{Allergy, DontUse, RatherNot} {
			k := rule(word, s)
			for _, f := range strings.Split(foods, "|") {
				if len(k.Hits(f, "")) != 1 {
					t.Errorf("%s has %s in it", f, word)
				}
				if (k.Blocks(f, "") != nil) != (s != RatherNot) {
					t.Errorf("%s, strength %d: %s", word, s, f)
				}
			}
		}
	}
}

func TestWhatOnlySoundsLikeIt(t *testing.T) {
	for word, foods := range map[string]string{
		"milk":      "coconut milk|coconut cream|oat milk|almond milk|soy milk|rice milk|peanut butter|almond butter|sunflower seed butter|cocoa butter|apple butter|butternut squash|butter lettuce|butter beans|cream of tartar|vegan butter|dairy-free cheese|coconut milk yogurt|eggplant",
		"butter":    "peanut butter|butternut squash|butter lettuce",
		"gluten":    "rice flour|almond flour|corn tortillas|rice noodles|buckwheat flour|gluten-free flour|gluten-free soy sauce|corn starch|rice|quinoa|sweet potato noodles|glass noodles|chickpea pasta|tapioca flour|white rice flour",
		"flour":     "rice flour|almond flour",
		"eggs":      "eggplant|vegan mayonnaise|eggless noodles",
		"nuts":      "coconut milk|nutmeg|butternut squash|water chestnuts|doughnuts",
		"tree nuts": "peanut butter|coconut|nutmeg",
		"peanuts":   "almonds|walnuts",
		"fish":      "shrimp|oyster sauce|vegan fish sauce|goldfish crackers",
		"shellfish": "oyster mushrooms|cod|crab apples",
		"pork":      "turkey bacon|beef sausage|chicken sausage|hamburger buns|graham crackers|smoked turkey sausage",
		"soy":       "coconut aminos|oat milk",
		"meat":      "vegetable broth|coconut meat|goat cheese|oyster mushrooms",
		"pea":       "peanut|peach",
		"ham":       "graham crackers",
	} {
		k := rule(word, Allergy)
		for _, f := range strings.Split(foods, "|") {
			if r := k.Hits(f, ""); len(r) > 0 {
				t.Errorf("%s has no %s", f, word)
			}
		}
	}
	// Only as much is free of it as the name says.
	k := rule("milk, gluten", DontUse)
	for f, want := range map[string]bool{"gluten-free flour, butter": true, "flour (gluten-free)": false, "gluten-free bread or flour": true, "vegan butter and cheese": true, "dairy-free cream cheese": false} {
		if got := k.Blocks(f, "") != nil; got != want {
			t.Errorf("%s: %v", f, got)
		}
	}
	if k.Blocks("flour", "gluten-free") != nil || k.Blocks("chicken", "or cheese") != nil {
		t.Error("the note")
	}
}

func TestAnAllergyIsStricter(t *testing.T) {
	for word, food := range map[string]string{"milk": "dark chocolate", "gluten": "rolled oats", "sesame": "burger buns", "fish": "kimchi", "egg": "ranch dressing"} {
		if rule(word, Allergy).Blocks(food, "") == nil {
			t.Errorf("%s can have %s", food, word)
		}
		if rule(word, DontUse).Blocks(food, "") != nil || len(rule(word, RatherNot).Hits(food, "")) > 0 {
			t.Errorf("%s: only for an allergy", food)
		}
	}
	if rule("milk", Allergy).Blocks("potatoes", "mashed with butter") == nil {
		t.Error("a note counts for an allergy")
	}
}

func TestTheListsAreRead(t *testing.T) {
	st := Settings{Allergies: "Peanuts and shrimp", KeepOut: "tofu; peanut, mushrooms", PreferNot: "no gluten, tofu"}
	var got []string
	for _, r := range st.FoodRules().List {
		got = append(got, r.Word+": "+r.How())
	}
	if s := strings.Join(got, ", "); s != "peanuts: allergy, shrimp: allergy, tofu: don't use, mushrooms: don't use, no gluten: prefer to avoid" {
		t.Error(s)
	}
	for word, want := range map[string]string{"fish": "any fish", "mustard": "only foods with this word", "almonds": "write tree nut", "milk": "any dairy"} {
		if got := readFoodRule(word, Allergy).Means(); !strings.Contains(got, want) {
			t.Errorf("%s: %s", word, got)
		}
	}
}

// An older version of the planner knows keep_out alone. It has to go on keeping
// allergies out, and what it saved has to be read as before.
func TestSettingsAreSafeForAnOlderVersion(t *testing.T) {
	b, err := json.Marshal(Settings{Allergies: "peanut, milk", KeepOut: "tofu, milk", PreferNot: "gluten"})
	if err != nil {
		t.Fatal(err)
	}
	var old struct {
		KeepOut string `json:"keep_out"`
	}
	if err := json.Unmarshal(b, &old); err != nil || old.KeepOut != "tofu, milk, peanut" {
		t.Error(old, err)
	}
	st := Defaults()
	if err := json.Unmarshal(b, &st); err != nil || st.Allergies != "peanut, milk" || st.KeepOut != "tofu" || st.PreferNot != "gluten" || st.Servings != 0 {
		t.Errorf("%+v %v", st, err)
	}
	st = Defaults()
	if err := json.Unmarshal([]byte(`{"servings":2,"keep_out":"mushroom"}`), &st); err != nil || st.KeepOut != "mushroom" || st.Allergies != "" || st.LunchAt != "12:00" {
		t.Errorf("%+v %v", st, err)
	}
}

func TestRecipesInRecipes(t *testing.T) {
	books := map[string][]Line{"sauce": {{Food: "yogurt"}, {Food: "stock", Recipe: "stock"}}, "stock": {{Food: "celery"}}, "loop": {{Food: "loop", Recipe: "loop"}}, "empty": {}}
	get := func(id string) (string, []Line, bool) {
		l, ok := books[id]
		if !ok {
			return "", nil, false
		}
		return id, l, true
	}
	k := rule("milk, celery", Allergy)
	for name, c := range map[string]struct {
		lines []Line
		want  string
	}{
		"inside":        {[]Line{{Food: "rice"}, {Food: "green sauce", Recipe: "sauce"}}, "yogurt (in the sauce), and milk is on your allergy list"},
		"further in":    {[]Line{{Food: "x", Recipe: "stock"}}, "celery (in the stock)"},
		"gone":          {[]Line{{Food: "rice"}, {Food: "green sauce", Recipe: "gone"}}, "what is in the green sauce can't be checked for milk or celery"},
		"empty":         {[]Line{{Food: "rice"}, {Food: "x", Recipe: "empty"}}, "what is in the empty can't be checked"},
		"in a circle":   {[]Line{{Food: "rice"}, {Food: "x", Recipe: "loop"}}, "can't be checked"},
		"nothing there": {nil, "no ingredients to check"},
		"fine":          {[]Line{{Food: "rice"}}, ""},
	} {
		lines, unread := Open(c.lines, get)
		got := k.Look("Dish", lines, unread)
		if out := got.Out(); c.want == "" && out != "" || !strings.Contains(out, c.want) {
			t.Errorf("%s: %q", name, out)
		}
		if l := got.Labels(); !strings.Contains(l, "read every label for milk or celery") || (c.want == "") != strings.Contains(l, "doesn't make it safe") {
			t.Errorf("%s: %q", name, l)
		}
	}
	// Without an allergy, what can't be read is no reason to leave a dish out.
	lines, unread := Open([]Line{{Food: "x", Recipe: "gone"}}, get)
	if x := rule("tofu", DontUse).Look("Dish", lines, unread); x.Out() != "" || len(x.Warnings()) != 0 || x.Labels() != "" {
		t.Errorf("%+v", x)
	}
}

func TestTheWordingGoesByTheStrength(t *testing.T) {
	st := Settings{Allergies: "peanut", KeepOut: "tofu", PreferNot: "gluten"}
	look := func(foods ...string) Kept {
		var l []Line
		for _, f := range foods {
			l = append(l, Line{Food: f})
		}
		return st.FoodRules().Look("Dish", l, nil)
	}
	if x := look("firm tofu"); x.Out() != "it has firm tofu, and you don't use tofu" || strings.Contains(strings.Join(x.Warnings(), ""), "llergy") {
		t.Errorf("%q %q", x.Out(), x.Warnings())
	}
	if x := look("peanuts", "tofu"); !strings.Contains(x.Out(), "peanut is on your allergy list") || len(x.Warnings()) != 2 {
		t.Errorf("%q %q", x.Out(), x.Warnings())
	}
	if x := look("flour"); x.Out() != "" || len(x.Warnings()) != 0 || !slices.Equal(x.Rather(), []string{"gluten"}) {
		t.Errorf("%+v", x)
	}
	if x := st.FoodRules().Look("Peanut stew", []Line{{Food: "sauce"}}, nil); !strings.Contains(x.Out(), "Peanut stew") {
		t.Errorf("only its name says so: %q", x.Out())
	}
	st.Allergies = ""
	if x := look("firm tofu"); x.Labels() != "" {
		t.Error(x.Labels())
	}
}

// ---- in the plan

func kitchenWith(st Settings) Problem {
	p := Problem{Settings: st, Seed: "w"}
	for _, x := range [][]string{{"Tofu bowl", "tofu"}, {"Toast", "bread"}, {"Rice and beans", "bean", "rice"}, {"Potatoes", "potato"}, {"Corn", "corn"}, {"Lentils", "lentil"},
		{"Chicken", "chicken"}, {"Turkey", "turkey"}, {"Squash", "squash"}, {"Quinoa", "quinoa"}, {"Chickpeas", "chickpea"}} {
		r := Recipe{ID: x[0], Name: x[0], Foods: x[1:], Features: map[string]bool{}}
		for _, f := range x[1:] {
			r.Lines = append(r.Lines, Line{Food: f})
		}
		r.Kept = st.FoodRules().Look(r.Name, r.Lines, nil)
		p.Recipes = append(p.Recipes, r)
	}
	return p
}

func TestPlansGoByEachStrength(t *testing.T) {
	for name, st := range map[string]Settings{"allergy": {Allergies: "soy"}, "don't use": {KeepOut: "tofu"}} {
		p := kitchenWith(st)
		p.Picks = map[int]int{0: 0, 3: 0} // the model insists
		if slices.Contains(Solve(p), 0) {
			t.Errorf("%s: planned", name)
		}
		if slices.Contains(Shortlist(p, 60, map[int]bool{0: true}), 0) {
			t.Errorf("%s: the model gets to choose it", name)
		}
		blank := slices.Repeat(Plan{-1}, len(Slots))
		if all := Alternatives(p, blank, 1); all[len(all)-1] != 0 || len(all) != len(p.Recipes) {
			t.Errorf("%s: %v", name, all)
		}
		if w := Understand("tofu bowl", p.Recipes); w.Recipe >= 0 || !w.Kept || !strings.Contains(w.Reason, "Tofu bowl isn't planned: it has tofu") {
			t.Errorf("%s: %+v", name, w)
		}
		before, after := make([]*Recipe, len(Slots)), make([]*Recipe, len(Slots))
		after[2] = &p.Recipes[0]
		if got := Breaks(st, before, after); len(got) != 1 || !strings.Contains(got[0], "can't be planned") {
			t.Errorf("%s: %v", name, got)
		}
		if got := Breaks(st, after, after); len(got) != 0 {
			t.Errorf("%s: there already: %v", name, got)
		}
		// Nothing else to cook: then nothing, and not that.
		p.Recipes, p.Picks = p.Recipes[:1], nil
		for _, r := range Solve(p) {
			if r != -1 {
				t.Errorf("%s: planned for want of others", name)
			}
		}
	}
	st := Settings{PreferNot: "gluten"}
	p := kitchenWith(st)
	if slices.Contains(Solve(p), 1) {
		t.Error("there was enough without it")
	}
	blank := slices.Repeat(Plan{-1}, len(Slots))
	if all := Alternatives(p, blank, 1); slices.Index(all, 1) < len(all)/2 {
		t.Errorf("not ranked lower: %v", all)
	}
	if w := Understand("toast", p.Recipes); w.Recipe != 1 {
		t.Errorf("still allowed when somebody asks: %+v", w)
	}
	after := make([]*Recipe, len(Slots))
	after[2] = &p.Recipes[1]
	if got := Breaks(st, make([]*Recipe, len(Slots)), after); len(got) != 0 {
		t.Error("it breaks no rule:", got)
	}
	p.Recipes = p.Recipes[:2]
	if !slices.Contains(Solve(p), 1) {
		t.Error("still allowed when there is little else")
	}
}

// ---- questions

func TestQuestionsAboutAllergiesAreRecognised(t *testing.T) {
	for q, want := range map[string]string{
		"Is this ok for a dairy allergy?":                          "never milk",
		"My son can't have dairy, can he eat this?":                "never milk",
		"My son can’t have dairy, can he eat this?":                "never milk",
		"Is there milk in this?":                                   "milk",
		"Are there any eggs in here?":                              "egg",
		"Does this have gluten in it?":                             "wheat or gluten",
		"does it contain nuts or soy?":                             "peanuts,tree nuts,soy",
		"She is allergic to mustard, is it ok?":                    "never mustard",
		"He's allergic to peanuts, mustard and celery":             "never peanuts,mustard,celery",
		"We have a guest with a kiwi allergy":                      "never kiwi",
		"she can't eat shellfish":                                  "never shellfish",
		"he doesn't eat pork":                                      "never pork",
		"Is this vegan?":                                           "never milk,egg,shellfish,fish,meat",
		"Can you make this gluten-free?":                           "never wheat or gluten",
		"lactose intolerant friend coming":                         "never milk",
		"Is this ok with our allergies?":                           "never sesame",
		"I don't have milk":                                        "-",
		"I don't have eggs, what can I use?":                       "-",
		"Do I have to stir the milk?":                              "-",
		"Does it have to simmer with the milk?":                    "-",
		"How long does it simmer?":                                 "-",
		"Is there a substitute in case the milk is off?":           "-",
		"Is there enough time in the evening?":                     "-",
		"Can I use fat-free yogurt?":                               "-",
		"Is there something in this that I can leave out for kids": "-",
	} {
		got := "-"
		if a := AskedOf(q, "", rule("sesame", Allergy).List); a != nil {
			var ws []string
			for _, r := range a.Foods {
				ws = append(ws, r.Word)
			}
			if got = strings.Join(ws, ","); a.Never {
				got = "never " + got
			}
		}
		if got != want {
			t.Errorf("%s: %q, want %q", q, got, want)
		}
	}
	if a := AskedOf("And eggs?", "Is this ok for a dairy allergy?", nil); a == nil || !a.Never || len(a.Foods) != 1 || a.Foods[0].Word != "egg" {
		t.Errorf("%+v", a)
	}
	if a := AskedOf("And eggs?", "How long does it simmer?", nil); a != nil {
		t.Errorf("%+v", a)
	}
}

func TestTheAnswerNeverSaysSafe(t *testing.T) {
	lines := []Line{{Food: "rice"}, {Food: "butter"}, {Food: "Dijon mustard"}, {Food: "dark chocolate"}}
	for q, want := range map[string]string{
		"dairy allergy":              "Butter usually has milk. Dark chocolate often has milk. Other things can have it too, so read the labels.",
		"allergic to mustard":        "Dijon mustard usually has mustard. Other things can have it too, so read the labels.",
		"allergic to kiwi":           "I can't check kiwi: read the labels.",
		"allergic to eggs":           "Nothing here has egg by its name. Other things can have it too, so read the labels.",
		"allergic to eggs and kiwi":  "I can't check kiwi: read the labels. Nothing here has egg by its name. Other things can have it too, so read the labels.",
		"is it safe for an allergy?": "I can't check that one: read the labels.",
	} {
		a := AskedOf(q, "", nil)
		if a == nil {
			t.Errorf("%s: not recognised", q)
			continue
		}
		if got, _ := a.Answer(lines, nil); got != want {
			t.Errorf("%s: %q", q, got)
		}
	}
	a := AskedOf("allergic to eggs", "", nil)
	if got, _ := a.Answer(lines, []string{"green sauce"}); !strings.HasPrefix(got, "I can't see what is in the green sauce. Nothing else here has egg by its name.") {
		t.Error(got)
	}
	if got, _ := a.Answer(nil, nil); strings.Contains(got, "Nothing") {
		t.Error(got)
	}
}

func TestMentions(t *testing.T) {
	k := Settings{Allergies: "milk", KeepOut: "tofu", PreferNot: "gluten"}.FoodRules()
	in := []Line{{Food: "butter"}}
	for text, want := range map[string]string{
		"Use firm tofu.": "tofu", "Stir in some yogurt.": "yogurt", "Melt the butter first.": "", "Add flour.": "", "Use coconut milk.": "",
		"Don't add cream.": "", "That has milk in it.": "", "Use oil instead of cream.": "", "Melt the butter with the cream.": "cream",
	} {
		got := ""
		for _, m := range k.Mentions(text, in...) {
			got += m.Food
		}
		if got != want {
			t.Errorf("%s: %q", text, got)
		}
	}
}
