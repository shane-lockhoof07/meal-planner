package planner

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"meal-planner/internal/grocery"
	"meal-planner/internal/plan"
)

// Ready-made changes. A small model knows which swap somebody needs, and gets
// lost in writing it down: amounts for tonight, which line, which steps. So
// the changes a question may be after are worked out here, the model names one
// by its letter, and the code writes it into the recipe.

// readySwaps are swaps with their amounts, the best first. "x0.75 oil" is that
// many times the line's own amount; "1 cup = 3 cup beans" goes by a measure.
// The first food takes the line's place. After the bar: what to do differently.
var readySwaps = map[string][]string{
	"lentil":           {"1 cup = 3 cup canned chickpeas | They're cooked already, so about 10 minutes is enough.", "1 cup = 3 cup canned white beans | They're cooked already, so about 10 minutes is enough.", "x1 split peas | They take 10 to 15 minutes longer, and a little more liquid."},
	"chickpea":         {"x1 white beans", "x1 cooked lentils"},
	"white bean":       {"x1 chickpeas"},
	"bean":             {"x1 chickpeas", "x1 cooked lentils"},
	"tofu":             {"x1 chickpeas | They only need warming through."},
	"chicken":          {"x1 turkey | Cook it through, to 165 F.", "x1 firm tofu | Brown it well; it only needs warming through."},
	"ground beef":      {"x1 ground turkey | Use a little more oil, and cook it to 165 F.", "x1 ground pork | Cook it to 160 F."},
	"salmon":           {"x1 trout | Thin fillets need less time.", "x1 cod"},
	"egg":              {"1 = 1 tablespoon ground flaxseed + 3 tablespoon water | Stir the flaxseed into the water and let it stand for 5 minutes. It binds, but it isn't for a dish that is mostly egg.", "1 = 0.25 cup plain yogurt | For meatballs, burgers and baking.", "1 = 0.25 cup applesauce | For baking; it gets denser and sweeter."},
	"buttermilk":       {"1 cup = 0.9375 cup milk + 1 tablespoon lemon juice | Stir the lemon juice into the milk and let it stand for 5 minutes.", "1 cup = 0.9375 cup milk + 1 tablespoon vinegar | Stir the vinegar into the milk and let it stand for 5 minutes.", "1 cup = 0.75 cup plain yogurt + 0.25 cup water | Thin the yogurt with the water first."},
	"milk":             {"x1 oat milk", "x1 soy milk", "1 cup = 0.5 cup cream + 0.5 cup water"},
	"cream":            {"x1 coconut milk | It tastes a little of coconut.", "x0.75 plain yogurt | Stir it in off the heat, so that it doesn't split.", "1 cup = 0.75 cup milk + 4 tablespoon butter | Melt the butter into the milk. It doesn't whip."},
	"sour cream":       {"x1 Greek yogurt"},
	"yogurt":           {"x1 sour cream", "x1 coconut yogurt"},
	"butter":           {"x0.75 olive oil"},
	"parmesan":         {"x1 pecorino | It's saltier, so salt at the end.", "x0.5 nutritional yeast"},
	"feta":             {"x1 goat cheese"},
	"coconut milk":     {"1 cup = 0.75 cup cream + 0.25 cup water"},
	"onion":            {"1 = 3 shallots", "1 = 1 leek | Use the white part.", "1 = 1 tablespoon onion powder | There's nothing to fry: stir it in with the liquid."},
	"shallot":          {"1 = 0.5 onion"},
	"leek":             {"1 = 0.5 onion"},
	"garlic":           {"1 clove = 0.125 teaspoon garlic powder | Add it with the liquid: it burns when it's fried."},
	"ginger":           {"1 tablespoon = 0.25 teaspoon ground ginger"},
	"spinach":          {"x1 kale | Slice it thin and give it a few minutes longer."},
	"kale":             {"x1 spinach | Stir it in at the very end."},
	"tomato":           {"1 can = 1.25 cup water + 3 tablespoon tomato paste"},
	"tomato paste":     {"1 tablespoon = 3 tablespoon tomato sauce | Let it cook down."},
	"bell pepper":      {"x1 zucchini"},
	"carrot":           {"x1 parsnips"},
	"potato":           {"x1 sweet potatoes | They need a little less time."},
	"mushroom":         {"x1 zucchini | Brown it well.", "x1 eggplant | Brown it well, with a little more oil."},
	"broth":            {"1 cup = 1 cup water + 1 teaspoon bouillon powder", "1 cup = 1 cup water + 1 teaspoon soy sauce"},
	"wine":             {"1 cup = 1 cup broth + 1 tablespoon lemon juice", "1 cup = 1 cup broth + 1 tablespoon vinegar"},
	"soy sauce":        {"x1 tamari", "x1 coconut aminos | It's sweeter and less salty.", "1 tablespoon = 1 tablespoon water + 0.25 teaspoon salt"},
	"fish sauce":       {"x1 soy sauce"},
	"lemon":            {"x1 lime", "1 = 2 tablespoon white wine vinegar"},
	"lemon juice":      {"x1 lime juice", "x1 white wine vinegar"},
	"lime":             {"x1 lemon"},
	"lime juice":       {"x1 lemon juice"},
	"vinegar":          {"x1 lemon juice"},
	"rice":             {"x1 quinoa | It takes 15 minutes, in twice as much liquid."},
	"quinoa":           {"x1 rice | White rice takes about 18 minutes."},
	"noodle":           {"x1 spaghetti | Go by the time on the package."},
	"spaghetti":        {"x1 noodles | Go by the time on the package."},
	"cornstarch":       {"x2 flour | Let it simmer for 3 minutes."},
	"breadcrumb":       {"x1 rolled oats", "x1 crushed crackers | They're salty: use less salt."},
	"baking powder":    {"1 teaspoon = 0.25 teaspoon baking soda + 0.5 teaspoon lemon juice"},
	"sugar":            {"x0.75 honey", "x0.75 maple syrup"},
	"honey":            {"x1 maple syrup", "x1.25 sugar"},
	"tahini":           {"x1 cashew butter", "x1 almond butter", "x1 sunflower seed butter", "x1 plain yogurt | Stir in a little oil."},
	"peanut butter":    {"x1 almond butter", "x1 sunflower seed butter"},
	"cilantro":         {"x1 parsley"},
	"parsley":          {"x1 cilantro"},
	"basil":            {"1 tablespoon = 1 teaspoon dried basil | Add it early."},
	"oregano":          {"x1 thyme"},
	"cumin":            {"x1 ground coriander", "x1 chili powder"},
	"olive oil":        {"x1 vegetable oil"},
	"smoked paprika":   {"x1 paprika"},
	"worcestershire":   {"x1 soy sauce"},
	"sesame oil":       {"x1 olive oil"},
	"cheddar":          {"x1 gouda cheese"},
	"mozzarella":       {"x1 provolone cheese"},
	"zucchini":         {"x1 summer squash", "x1 eggplant"},
	"eggplant":         {"x1 zucchini"},
	"sweet potato":     {"x1 butternut squash", "x1 carrots"},
	"butternut squash": {"x1 sweet potatoes"},
	"broccoli":         {"x1 cauliflower"},
	"cauliflower":      {"x1 broccoli | It needs a little less time."},
	"celery":           {"x1 fennel"},
}

type readyPart struct {
	quantity   float64
	unit, food string
}

// ready is one change that is worked out, for the amounts of tonight.
type ready struct {
	letter string
	action string // replace, leave_out or amount
	line   int    // from 0
	parts  []readyPart
	tip    string
	text   string
}

var (
	wants      = regexp.MustCompile(`(?i)\b(?:(?:don'?t|do not|didn'?t|doesn'?t) (?:have|like|want|eat|buy|get)|(?:have|got|there'?s|there is|with) no|^no|out of|forgot|missing|instead|replace|swap|substitut\w*|without|hates?|can'?t stand|leave|skip|omit|only have|use up|twice|doubled?|triple|half)\b`)
	leaves     = regexp.MustCompile(`(?i)\b(?:leave|skip|omit|without|hates?|can'?t stand|(?:don'?t|do not|doesn'?t) (?:like|want|eat))\b`)
	times      = regexp.MustCompile(`(?i)\b(twice|doubled?|triple|half)\b(?:\s+(?:the|as much|as many|of the|amount of|an?)\b)*\s*(\w+)?`)
	leavesOut  = regexp.MustCompile(`(?i)\b(?:skip|leav\w+|omit|without|no)\b`)
	word       = regexp.MustCompile(`[\pL\d]+(?:'s)?`)
	amountsAt  = regexp.MustCompile(`(?i)(?:^|[^\w./])((?:` + amountWords + `)(?:\s*(?:` + measureWords + `|cans?|cloves?))?\s+(?:of\s+)?(?:the\s+)?)$`)
	preparedAs = regexp.MustCompile(`^(?:canned|cooked|plain|firm|rolled|crushed|Greek|ground) `) // said without it, it's the same food
	pieces     = []string{"", "piece", "whole", "small", "medium", "large"}
	// What may follow a food's name and it's still that food.
	cuts = []string{"thigh", "breast", "drumstick", "fillet", "filet", "cheese", "clof", "leaf", "sauce"}
)

// readyNames are the keys, the longest first: "coconut milk" isn't milk.
var readyNames = func() []string {
	var out []string
	for k := range readySwaps {
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	return out
}()

// readyFor is the key for a line's food: what the food is, not what is in its
// name. Rice noodles are no rice, and almond flour is no almonds.
func readyFor(food string) string {
	ws := strings.Fields(plan.FoodWords(food))
	for len(ws) > 1 && slices.Contains(cuts, ws[len(ws)-1]) && ws[len(ws)-2] != "soy" && ws[len(ws)-2] != "fish" && ws[len(ws)-2] != "tomato" {
		ws = ws[:len(ws)-1]
	}
	text := " " + strings.Join(ws, " ")
	for _, k := range readyNames {
		if !strings.HasSuffix(text, " "+plan.FoodWords(k)) {
			continue
		}
		switch before := strings.Fields(strings.TrimSuffix(text, " "+plan.FoodWords(k))); {
		case k == "bean" && slices.Contains(before, "green"),
			k == "lentil" && (slices.Contains(before, "cooked") || slices.Contains(before, "canned")),
			k == "butter" && len(before) > 0 && !slices.Contains([]string{"unsalted", "salted", "melted", "cold", "soft", "softened"}, before[len(before)-1]),
			k == "cream" && slices.Contains([]string{"ice", "coconut"}, strings.Join(before, " ")):
			return ""
		}
		return k
	}
	return ""
}

// asksFor: the question speaks of this line.
func asksFor(q, food string) bool {
	text := " " + plan.FoodWords(q) + " "
	if k := readyFor(food); k != "" {
		// A longer name in the question is another food.
		for _, n := range readyNames {
			if w := " " + plan.FoodWords(n) + " "; n != k && len(n) > len(k) && strings.Contains(n, k) {
				text = strings.ReplaceAll(text, w, " | ")
			}
		}
		if strings.Contains(text, " "+plan.FoodWords(k)+" ") {
			return true
		}
		if whole, ok := strings.CutSuffix(k, " juice"); ok && strings.Contains(text, " "+whole+" ") {
			return true
		}
	}
	return mentions(text, food, nil)
}

// ready lists the changes that a question may be after.
func (c *cooking) ready(st plan.Settings, q string, not string) []ready {
	if c.noFacts || !wants.MatchString(q) {
		return nil
	}
	var out []ready
	add := func(r ready) {
		if len(out) < 8 {
			r.letter = string(rune('A' + len(out)))
			out = append(out, r)
		}
	}
	not = " " + plan.FoodWords(not) + " "
	for i, l := range c.now().Lines {
		if l.Food == "" || !asksFor(q, l.Food) {
			continue
		}
		have := l.Quantity * c.meal.Scale
		if m := times.FindStringSubmatch(q); m != nil && have > 0 && !strings.EqualFold(m[2], "hour") {
			f := map[string]float64{"t": 2, "d": 2, "h": 0.5}[strings.ToLower(m[1][:1])]
			if strings.EqualFold(m[1], "triple") {
				f = 3
			}
			more := l
			more.Quantity *= f
			add(ready{action: "amount", line: i, parts: []readyPart{{have * f, l.Unit, l.Food}}, text: fmt.Sprintf("%s instead of %s", c.text(more), c.text(l))})
			continue
		}
		if leaves.MatchString(q) {
			add(ready{action: "leave_out", line: i, text: "leave out the " + l.Food})
		}
		for _, spec := range readySwaps[readyFor(l.Food)] {
			parts, tip, ok := mix(spec, have, l.Unit)
			var foods, say []string
			for _, p := range parts {
				foods = append(foods, p.food)
				say = append(say, cookLine(VersionLine{From: -1, Quantity: p.quantity, Unit: p.unit, Food: p.food}, nil, 1))
			}
			if !ok || keptOut(st, foods) || strings.Contains(not, " "+plan.FoodWords(parts[0].food)+" ") {
				continue
			}
			text := strings.Join(say, " and ") + " instead of " + c.text(l)
			if tip != "" {
				text += ". " + strings.TrimSuffix(tip, ".")
			}
			add(ready{action: "replace", line: i, parts: parts, tip: tip, text: text})
		}
	}
	return out
}

// mix works a spec of readySwaps out for an amount.
func mix(spec string, have float64, unit string) (parts []readyPart, tip string, ok bool) {
	spec, tip, _ = strings.Cut(spec, " | ")
	if by, food, _ := strings.Cut(spec, " "); by[0] == 'x' {
		n, err := strconv.ParseFloat(by[1:], 64)
		return []readyPart{{have * n, unit, food}}, tip, err == nil
	}
	per, rest, _ := strings.Cut(spec, " = ")
	n, of, _ := strings.Cut(per, " ")
	base, _ := strconv.ParseFloat(n, 64)
	if have <= 0 || base <= 0 {
		return nil, "", false
	}
	f := have / base
	switch a, b := unitOf(unit), unitOf(of); {
	case of == "" && slices.Contains(pieces, strings.TrimSuffix(strings.ToLower(unit), "s")), of != "" && sameUnit(unit, of):
	case of != "" && b.size > 0 && a.size > 0 && a.weight == b.weight && isMeasure(unit):
		f *= a.size / b.size
	default:
		return nil, "", false
	}
	for _, x := range strings.Split(rest, " + ") {
		ws := strings.SplitN(x, " ", 3)
		q, err := strconv.ParseFloat(ws[0], 64)
		if err != nil || len(ws) < 2 {
			return nil, "", false
		}
		p := readyPart{q * f, "", strings.Join(ws[1:], " ")}
		if len(ws) == 3 && isMeasure(ws[1]) {
			p.unit, p.food = ws[1], ws[2]
			p.quantity, p.unit = handy(p.quantity, p.unit)
		}
		parts = append(parts, p)
	}
	return parts, tip, true
}

func isMeasure(s string) bool {
	m := measure.FindString(s)
	return m != "" && len(m) == len(strings.TrimSpace(s))
}

// handy is an amount in the spoon or cup somebody takes for it.
func handy(q float64, unit string) (float64, string) {
	if unit == "teaspoon" && q >= 3 {
		q, unit = q/3, "tablespoon"
	}
	if unit == "tablespoon" && q >= 4 {
		q, unit = q/16, "cup"
	}
	if unit == "cup" && q < 0.25 {
		q, unit = q*16, "tablespoon"
	}
	if unit == "tablespoon" && q < 0.5 {
		q, unit = q*3, "teaspoon"
	}
	return q, unit
}

// offered is how the model reads them.
func offered(list []ready) string {
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nReady-made changes, with the amounts for tonight:")
	for _, r := range list {
		fmt.Fprintf(&b, "\n%s. %s", r.letter, r.text)
	}
	b.WriteString("\nIf one is what they need, put its letter in \"apply\", leave \"changes\" and \"steps\" empty, and tell them about that one. Go by what they say they have. If they need none of these, leave \"apply\" empty.")
	return b.String()
}

// picked are the ready-made changes an answer is about: the ones it names by
// letter, or else the one it speaks of. again: it was asked for a letter, so
// the food that takes the place is enough, without what goes with it.
func picked(list []ready, r cookReply, again bool) []ready {
	var out []ready
	take := func(x ready) {
		if !slices.ContainsFunc(out, func(o ready) bool { return o.line == x.line }) {
			out = append(out, x)
		}
	}
	for _, l := range r.Apply {
		for _, x := range list {
			if strings.EqualFold(strings.TrimSpace(l), x.letter) {
				take(x)
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	text := " " + plan.FoodWords(r.Answer) + " "
	for _, x := range list {
		says := x.action == "amount" || leavesOut.MatchString(r.Answer)
		if x.action == "replace" {
			says = true
			for i, p := range x.parts {
				says = says && (again && i > 0 && x.parts[0].food != "water") || says && (p.food == "water" || strings.Contains(text, " "+plan.FoodWords(preparedAs.ReplaceAllString(p.food, ""))+" "))
			}
		}
		if says && !(x.action != "replace" && len(out) > 0) {
			take(x)
		}
	}
	return out
}

// apply writes ready-made changes as the model would have: the lines, and the
// steps with the new food's name.
func (c *cooking) apply(list []ready, r *cookReply) {
	r.Changes, r.Steps = nil, nil
	now := c.now()
	texts := make([]string, len(now.Steps))
	for i, s := range now.Steps {
		texts[i] = s.Text
	}
	for _, x := range list {
		gone := now.Lines[x.line].Food
		if x.action == "leave_out" {
			r.Changes = append(r.Changes, cookChange{Action: x.action, Line: x.line + 1})
			continue
		}
		var names []string
		for i, p := range x.parts {
			ch := cookChange{Action: x.action, Line: x.line + 1, Quantity: p.quantity, Unit: p.unit, Food: p.food}
			if i > 0 {
				ch.Action, ch.Line = "add", 0
			}
			r.Changes = append(r.Changes, ch)
			if p.food != "water" || i == 0 {
				names = append(names, p.food)
			}
		}
		if x.action == "amount" {
			continue
		}
		var others []string
		for i, l := range now.Lines {
			if i != x.line {
				others = append(others, l.Food)
			}
		}
		if slices.ContainsFunc(others, func(f string) bool { return grocery.SameFood(f, gone) }) {
			continue // another line has it still
		}
		tip := x.tip
		for i, s := range texts {
			to := rename(s, gone, strings.Join(names, " and "), others)
			if to == s {
				continue
			}
			if tip != "" {
				to += " (" + strings.TrimSuffix(tip, ".") + ".)"
				tip = ""
			}
			texts[i] = to
		}
	}
	for i, s := range now.Steps {
		if texts[i] != s.Text {
			r.Steps = append(r.Steps, cookStepText{Step: i + 1, Text: texts[i]})
		}
	}
}

// rename has a step speak of another food: by the old one's name, or the last
// word of it where no other food ends in that. An amount before it goes, as
// that was the old one's. A step that has the new food already stays.
func rename(step, gone, to string, others []string) string {
	if strings.Contains(" "+plan.FoodWords(step)+" ", " "+plan.FoodWords(to)+" ") {
		return step
	}
	at := word.FindAllStringIndex(step, -1)
	words := make([]string, len(at))
	for i, x := range at {
		words[i] = plan.FoodWords(step[x[0]:x[1]])
	}
	runs := func(name []string, each func(i int)) {
		for i := 0; len(name) > 0 && i+len(name) <= len(words); i++ {
			if slices.Equal(words[i:i+len(name)], name) {
				each(i)
			}
		}
	}
	name := strings.Fields(plan.FoodWords(gone))
	if len(name) == 0 {
		return step
	}
	last := name[len(name)-1:]
	taken := make([]bool, len(words))
	for _, f := range others {
		ws := strings.Fields(plan.FoodWords(f))
		if len(ws) > 0 && ws[len(ws)-1] == last[0] {
			last = nil
			break
		}
	}
	for _, f := range others {
		ws := strings.Fields(plan.FoodWords(f))
		runs(ws, func(i int) {
			for k := range ws {
				taken[i+k] = true
			}
		})
	}
	type span struct{ from, to int }
	var spans []span
	find := func(name []string) {
		runs(name, func(i int) {
			for k := range name {
				if taken[i+k] {
					return
				}
			}
			for k := range name {
				taken[i+k] = true
			}
			spans = append(spans, span{at[i][0], at[i+len(name)-1][1]})
		})
	}
	find(name)
	find(last)
	if k := strings.Fields(plan.FoodWords(readyFor(gone))); len(k) > 0 && last != nil {
		find(k) // "the chicken" is the chicken thighs
	}
	slices.SortFunc(spans, func(a, b span) int { return b.from - a.from })
	for _, s := range spans {
		before, after := step[:s.from], step[s.to:]
		new := to
		if m := amountsAt.FindStringSubmatchIndex(before); m != nil {
			before = before[:m[2]]
		}
		if strings.TrimSpace(before) == "" {
			new = strings.ToUpper(new[:1]) + new[1:]
		}
		step = before + new + after
	}
	return step
}

// ---- a dish that went wrong, and allergies

var rescues = []struct {
	when *regexp.Regexp
	text string
}{
	{regexp.MustCompile(`(?i)\b(?:too|very|so) salty|over-?salted|too much salt\b`), "Too salty: thin it with unsalted water or broth, or add more of the unsalted ingredients; a spoon of cream, yogurt or coconut milk, or a squeeze of lemon, hides it. A potato doesn't draw salt out."},
	{regexp.MustCompile(`(?i)\btoo (?:spicy|hot)\b|too much (?:chil[ei]|cayenne|pepper)`), "Too spicy: stir in cream, yogurt or coconut milk, or a little sugar, or make more of the rest."},
	{regexp.MustCompile(`(?i)\btoo (?:sour|acidic|tart)\b|too much (?:lemon|vinegar|lime)`), "Too sour: add a pinch of sugar, or cream or butter; in a sauce a pinch of baking soda."},
	{regexp.MustCompile(`(?i)\btoo sweet\b|too much sugar`), "Too sweet: add lemon juice or vinegar, a little at a time, and a pinch of salt."},
	{regexp.MustCompile(`(?i)\btoo (?:thin|watery|runny|liquid)\b|\bthicken\b`), "Too thin: let it simmer without the lid, or stir 1 tablespoon cornstarch into 1 tablespoon cold water, add it and let it bubble for a minute."},
	{regexp.MustCompile(`(?i)\btoo thick\b`), "Too thick: stir in hot water or broth, a splash at a time."},
	{regexp.MustCompile(`(?i)\bburn(?:t|ed|ing)?\b|\bstuck to\b|\bscorch`), "Burnt at the bottom: take it off the heat, don't stir or scrape, and pour what is on top into a clean pan. If that tastes burnt too, it can't be saved."},
	{regexp.MustCompile(`(?i)\b(?:curdled|split|separated|lumpy|lumps)\b`), "Split or lumpy: take it off the heat and whisk in a splash of cold cream or water, or blend it and pour it through a sieve."},
	{regexp.MustCompile(`(?i)\bbland\b|no (?:taste|flavou?r)|\btasteless\b|doesn'?t taste`), "Bland: salt first, then something sour such as lemon juice or vinegar; soy sauce or parmesan deepens it."},
}

var callsFree = regexp.MustCompile(`(?i)\b(?:(?:gluten|wheat|nut|peanut|dairy|milk|lactose|egg|soy|sesame|fish|shellfish|allergen)s?[- ]free|(?:without|no|free of|doesn'?t (?:have|contain)|does not (?:have|contain)) (?:the |any |added )?(?:gluten|wheat|nuts?|peanuts?|dairy|lactose|soy|sesame|allergens?)|allergy[- ](?:safe|friendly)|safe (?:for|if)[^.]*allerg\w*)\b`)

var asksAllergy = regexp.MustCompile(`(?i)\b(?:allerg\w*|intoleran\w*|celiac|coeliac|\w+[- ]free|contains?|vegan|vegetarian)\b`)

// allergens: what somebody asks about, and the foods that have it by their name.
var allergens = []struct {
	name  string
	when  *regexp.Regexp
	foods string
}{
	{"wheat or gluten", regexp.MustCompile(`(?i)\b(?:wheat|gluten|celiac|coeliac)\b`), "flour noodle pasta spaghetti penne macaroni lasagna orzo couscous bulgur farro barley rye seitan bread breadcrumb panko tortilla cracker beer pita bun roll soy sauce|teriyaki|worcestershire"},
	{"milk", regexp.MustCompile(`(?i)\b(?:dairy|milk|lactose|vegan)\b`), "milk buttermilk butter cream yogurt cheese parmesan pecorino feta mozzarella cheddar ricotta halloumi ghee whey"},
	{"egg", regexp.MustCompile(`(?i)\b(?:eggs?|vegan)\b`), "egg mayonnaise mayo meringue"},
	{"peanuts", regexp.MustCompile(`(?i)\b(?:peanuts?|nuts?)\b`), "peanut satay"},
	{"tree nuts", regexp.MustCompile(`(?i)\b(?:nuts?|almonds?|cashews?|walnuts?|pecans?|hazelnuts?|pistachios?)\b`), "nut almond cashew walnut pecan hazelnut pistachio macadamia pesto"},
	{"soy", regexp.MustCompile(`(?i)\bsoya?\b`), "soy tofu tempeh edamame miso tamari teriyaki"},
	{"sesame", regexp.MustCompile(`(?i)\bsesame\b`), "sesame tahini hummus"},
	{"shellfish", regexp.MustCompile(`(?i)\b(?:shellfish|shrimp|crab)\b`), "shrimp prawn crab lobster scallop clam mussel oyster"},
	{"fish", regexp.MustCompile(`(?i)\b(?:fish|vegan|vegetarian)\b`), "fish salmon cod trout tuna tilapia halibut anchovy worcestershire"},
	{"meat", regexp.MustCompile(`(?i)\b(?:vegan|vegetarian)\b`), "chicken beef pork turkey lamb bacon ham sausage prosciutto gelatin"},
}

// Foods whose name has another in it.
var notThat = regexp.MustCompile(`(?i)\b(?:(?:coconut|oat|almond|soy|cashew|rice)\s+(?:milk|cream|yogurt|flour|noodles?)|(?:peanut|almond|cashew|seed|cocoa|apple|nut)\s+butter|butter\s*(?:nut|bean)s?(?:\s+squash)?|cream of tartar|corn tortillas?|eggplants?|nutmeg|butternut)\b`)

// allergy answers by the names of what is in it. have: the foods that have it.
func (c *cooking) allergy(q string) (say string, have []string) {
	if !asksAllergy.MatchString(q) {
		return "", nil
	}
	var said []string
	for _, a := range allergens {
		if !a.when.MatchString(q) {
			continue
		}
		var in []string
		for _, l := range c.now().Lines {
			food := l.Food
			if a.name == "wheat or gluten" || a.name == "milk" || a.name == "egg" {
				food = notThat.ReplaceAllString(food, " ")
			}
			text := " " + plan.FoodWords(food) + " "
			if slices.ContainsFunc(strings.Split(strings.ReplaceAll(a.foods, "soy sauce", "soy_sauce"), " "), func(group string) bool {
				return slices.ContainsFunc(strings.Split(group, "|"), func(w string) bool {
					return strings.Contains(text, " "+plan.FoodWords(strings.ReplaceAll(w, "_", " "))+" ")
				})
			}) {
				in = append(in, l.Food)
			}
		}
		if len(in) > 0 {
			said = append(said, fmt.Sprintf("%s usually has %s.", plain(capital(strings.Join(in, ", "))), a.name))
			have = append(have, in...)
		} else {
			said = append(said, fmt.Sprintf("Nothing here has %s by its name.", a.name))
		}
	}
	if len(said) == 0 {
		return "", nil
	}
	if len(have) > 0 { // what isn't in it doesn't matter then
		said = slices.DeleteFunc(said, func(s string) bool { return strings.HasPrefix(s, "Nothing here") })
	}
	return strings.Join(said, " ") + " Other things can have it too, so read the labels.", have
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
