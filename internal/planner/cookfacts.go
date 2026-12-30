package planner

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"meal-planner/internal/plan"
)

// Facts for the model that answers while cooking. A small model answers fast,
// and knows little for sure: swaps that work, temperatures and sums are looked
// up here and given along with the question, for it to put in words.

type swapFact struct {
	to   []string // the foods it brings, to check against what is kept out
	text string
}

func fact(text string, to ...string) swapFact { return swapFact{to, text} }

// swapFacts are swaps found in most cookbooks, the closest first. The keys
// are matched as whole words, singular or plural.
var swapFacts = map[string][]swapFact{
	"lentil":           {fact("canned or cooked beans or chickpeas, about 3 cups for 1 cup of dry lentils; they only need heating through, 10 minutes", "chickpea", "bean"), fact("split peas, the same amount, 10 to 15 minutes longer and more liquid", "split pea")},
	"chickpea":         {fact("white beans, the same amount", "white bean"), fact("cooked lentils, the same amount", "lentil")},
	"bean":             {fact("another canned bean or chickpeas, the same amount", "chickpea", "bean"), fact("cooked lentils, the same amount", "lentil")},
	"tofu":             {fact("chickpeas, the same weight", "chickpea"), fact("chicken in small pieces, the same weight, cooked through", "chicken"), fact("eggs, scrambled in", "egg")},
	"chicken":          {fact("turkey, the same weight, cooked through", "turkey"), fact("firm tofu, the same weight, browned", "tofu"), fact("chickpeas, the same weight, only heated through", "chickpea")},
	"ground beef":      {fact("ground turkey or chicken, the same weight, with a little more oil", "turkey", "chicken"), fact("cooked lentils or crumbled tofu, the same weight", "lentil", "tofu")},
	"salmon":           {fact("another fillet such as trout or cod, the same weight; thin ones need less time", "trout", "cod")},
	"egg":              {fact("as a binder, for 1 egg: 1 tablespoon ground flaxseed with 3 tablespoons water, after 5 minutes", "flaxseed"), fact("in baking, for 1 egg: 1/4 cup applesauce or mashed banana; denser and sweeter", "applesauce", "banana")},
	"buttermilk":       {fact("for 1 cup: 1 tablespoon lemon juice or vinegar, filled up to 1 cup with milk, after 5 minutes", "milk", "lemon"), fact("for 1 cup: 3/4 cup plain yogurt thinned with 1/4 cup water or milk", "yogurt")},
	"milk":             {fact("an unsweetened plant milk such as oat or soy, the same amount", "oat milk", "soy milk"), fact("half cream, half water, the same amount", "cream")},
	"cream":            {fact("full-fat coconut milk, the same amount; it tastes of coconut", "coconut milk"), fact("plain yogurt or sour cream, 3/4 of the amount, stirred in off the heat so it doesn't split", "yogurt", "sour cream"), fact("for 1 cup in a sauce: 3/4 cup milk with 1/4 cup melted butter; it doesn't whip", "milk", "butter")},
	"sour cream":       {fact("plain Greek yogurt, the same amount", "yogurt")},
	"yogurt":           {fact("sour cream, the same amount", "sour cream"), fact("coconut yogurt, the same amount", "coconut yogurt")},
	"butter":           {fact("olive or neutral oil, 3/4 of the amount, for frying and most cooking", "oil")},
	"parmesan":         {fact("pecorino or another hard cheese, the same amount; pecorino is saltier", "pecorino cheese"), fact("nutritional yeast, half the amount", "nutritional yeast")},
	"feta":             {fact("goat cheese or crumbled halloumi, the same amount", "goat cheese", "halloumi"), fact("olives or capers for the salt, a small handful", "olive")},
	"coconut milk":     {fact("cream, 3/4 of the amount, with water", "cream"), fact("cashew butter, 1/4 cup stirred into 1 cup of water", "cashew butter")},
	"onion":            {fact("shallots or the white part of leeks, the same amount; milder", "shallot", "leek"), fact("for 1 onion: 1 tablespoon onion powder", "onion powder")},
	"shallot":          {fact("onion, half the amount, with a little garlic", "onion")},
	"leek":             {fact("onion, half the amount; stronger", "onion")},
	"garlic":           {fact("for 1 clove: 1/8 teaspoon garlic powder", "garlic powder")},
	"ginger":           {fact("for 1 tablespoon fresh: 1/4 teaspoon ground ginger", "ground ginger")},
	"spinach":          {fact("kale or chard, the same weight, thinly sliced and cooked a few minutes longer", "kale", "chard"), fact("frozen spinach, half the weight, squeezed dry", "spinach")},
	"kale":             {fact("spinach, the same weight, stirred in at the end", "spinach"), fact("cabbage, the same weight, thinly sliced", "cabbage")},
	"tomato":           {fact("canned tomatoes: a 14 ounce can for about 1 pound of fresh ones", "tomato"), fact("for a 14 ounce can: 3 tablespoons tomato paste with 1 1/4 cups water", "tomato paste")},
	"tomato paste":     {fact("for 1 tablespoon: 3 tablespoons tomato sauce or canned tomato, cooked down", "tomato sauce")},
	"bell pepper":      {fact("zucchini or carrot, the same amount; carrot takes longer", "zucchini", "carrot")},
	"carrot":           {fact("parsnip or sweet potato, the same amount", "parsnip", "sweet potato")},
	"potato":           {fact("sweet potato, the same weight, a little less time", "sweet potato"), fact("parsnip or turnip, the same weight", "parsnip", "turnip")},
	"mushroom":         {fact("zucchini or eggplant, the same weight, browned well", "zucchini", "eggplant")},
	"broth":            {fact("water with a bouillon cube, or with a little soy sauce, the same amount", "water", "soy sauce"), fact("water with more salt, herbs and a spoon of tomato paste, the same amount", "water")},
	"wine":             {fact("broth, the same amount, with 1 tablespoon of vinegar or lemon juice for each cup", "broth", "vinegar")},
	"soy sauce":        {fact("tamari, the same amount", "tamari"), fact("coconut aminos, the same amount; sweeter and less salty", "coconut aminos"), fact("salt, 1/4 teaspoon for each tablespoon of soy sauce, with a splash of water", "salt")},
	"fish sauce":       {fact("soy sauce, the same amount, with a squeeze of lime", "soy sauce")},
	"lemon":            {fact("lime, the same amount", "lime"), fact("for the juice of 1 lemon: 1 to 2 tablespoons of white wine vinegar", "vinegar")},
	"lime":             {fact("lemon, the same amount", "lemon")},
	"vinegar":          {fact("lemon or lime juice, the same amount", "lemon")},
	"rice":             {fact("quinoa, the same amount, 15 minutes with twice the water", "quinoa"), fact("bulgur or couscous, the same amount; much quicker", "bulgur", "couscous")},
	"quinoa":           {fact("rice, the same amount; white takes about 18 minutes, brown about 40", "rice"), fact("couscous or bulgur, the same amount; quicker", "couscous", "bulgur")},
	"pasta":            {fact("another shape or noodles, the same weight, for the time on the package", "noodle"), fact("rice or potatoes under the same sauce", "rice", "potato")},
	"flour":            {fact("to thicken: half the amount of cornstarch, mixed with cold water first", "cornstarch")},
	"cornstarch":       {fact("twice the amount of flour, simmered 3 minutes", "flour"), fact("the same amount of potato starch, at the end", "potato starch")},
	"breadcrumb":       {fact("crushed crackers or toast, the same amount", "cracker", "bread"), fact("rolled oats, the same amount", "oats")},
	"baking powder":    {fact("for 1 teaspoon: 1/4 teaspoon baking soda with 1/2 teaspoon cream of tartar or lemon juice", "baking soda", "lemon")},
	"sugar":            {fact("honey or maple syrup, 3/4 of the amount, with a little less liquid", "honey", "maple syrup")},
	"honey":            {fact("maple syrup, the same amount", "maple syrup"), fact("sugar, 1 1/4 times the amount, with a splash of water", "sugar")},
	"tahini":           {fact("cashew or almond butter, the same amount", "cashew butter", "almond butter"), fact("sunflower seed butter, the same amount", "sunflower seed butter"), fact("plain yogurt with a little oil, the same amount", "yogurt")},
	"peanut butter":    {fact("almond butter, the same amount", "almond butter"), fact("sunflower seed butter or tahini, the same amount", "sunflower seed butter", "tahini")},
	"cilantro":         {fact("parsley with a squeeze of lime, the same amount", "parsley", "lime")},
	"parsley":          {fact("cilantro or chives, the same amount", "cilantro", "chives")},
	"basil":            {fact("for 1 tablespoon fresh: 1 teaspoon dried basil or oregano, added earlier", "dried basil", "oregano")},
	"oregano":          {fact("thyme or marjoram, the same amount", "thyme", "marjoram")},
	"cumin":            {fact("ground coriander or chili powder, the same amount", "coriander", "chili powder")},
	"olive oil":        {fact("another cooking oil, the same amount", "oil")},
	"smoked paprika":   {fact("paprika, the same amount, with a pinch of cumin", "paprika", "cumin")},
	"worcestershire":   {fact("soy sauce, the same amount, with a drop of vinegar", "soy sauce", "vinegar")},
	"mirin":            {fact("for 1 tablespoon: 1 tablespoon rice vinegar with 1/2 teaspoon sugar", "vinegar", "sugar")},
	"mustard":          {fact("for 1 tablespoon: 1 teaspoon dry mustard with 2 teaspoons vinegar", "mustard", "vinegar")},
	"sesame oil":       {fact("another oil, the same amount; toasted sesame seeds give the taste", "oil", "sesame seed")},
	"cheddar":          {fact("Monterey Jack, gouda or another melting cheese, the same amount", "gouda cheese")},
	"mozzarella":       {fact("Monterey Jack or provolone, the same amount", "provolone cheese")},
	"zucchini":         {fact("summer squash or eggplant, the same weight", "squash", "eggplant")},
	"eggplant":         {fact("zucchini or mushrooms, the same weight", "zucchini", "mushroom")},
	"sweet potato":     {fact("butternut squash or carrots, the same weight", "butternut squash", "carrot")},
	"butternut squash": {fact("sweet potato or pumpkin, the same weight", "sweet potato", "pumpkin")},
	"broccoli":         {fact("cauliflower or green beans, the same weight", "cauliflower", "green bean")},
	"cauliflower":      {fact("broccoli, the same weight, a little less time", "broccoli")},
	"celery":           {fact("fennel or carrot, the same amount", "fennel", "carrot")},
	"shrimp":           {fact("firm white fish in pieces or scallops, the same weight", "cod", "scallop"), fact("chicken in small pieces, the same weight, cooked through", "chicken")},
	"green onion":      {fact("chives, or the green of a leek sliced thin, the same amount", "chives", "leek")},
	"white bean":       {fact("chickpeas or another canned bean, the same amount", "chickpea", "bean")},
}

// swapNames are the keys, the longest first: "coconut milk" isn't milk.
var swapNames = func() []string {
	var out []string
	for k := range swapFacts {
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

// Safe temperatures inside, as the USDA gives them.
var doneFacts = []struct{ food, text string }{
	{"chicken", "Chicken and turkey are done at 165 F (74 C) in the thickest part."},
	{"turkey", "Chicken and turkey are done at 165 F (74 C) in the thickest part."},
	{"ground beef", "Ground beef, pork and lamb are done at 160 F (71 C)."},
	{"sausage", "Fresh sausage of beef or pork is done at 160 F (71 C), of chicken or turkey at 165 F (74 C)."},
	{"beef", "Whole cuts of beef, pork and lamb are safe at 145 F (63 C), after 3 minutes' rest. Ground, they need 160 F (71 C)."},
	{"pork", "Whole cuts of beef, pork and lamb are safe at 145 F (63 C), after 3 minutes' rest. Ground, they need 160 F (71 C)."},
	{"lamb", "Whole cuts of beef, pork and lamb are safe at 145 F (63 C), after 3 minutes' rest. Ground, they need 160 F (71 C)."},
	{"egg", "Dishes with egg are done at 160 F (71 C); fried or boiled eggs when white and yolk are firm."},
	{"leftover", "Leftovers are reheated to 165 F (74 C)."},
	{"bean", "Dried beans, kidney beans above all, are boiled hard for at least 10 minutes before they simmer. Canned ones are cooked already."},
}

var fishFact = "Fish is done at 145 F (63 C), or when it's opaque and flakes with a fork."

var (
	asksSwap = regexp.MustCompile(`(?i)\b(?:no|not|don'?t|without|forgot|missing|lack|instead|replace|swap|substitut\w*|out of|ran out|skip|leave out|allerg\w*|only have|use)\b`)
	asksDone = regexp.MustCompile(`(?i)\b(?:done|cooked|ready|raw|pink|safe|temp\w*|thermometer|degrees|reheat\w*|undercooked)\b`)

	measured = regexp.MustCompile(`(?i)(?:^|[^\w./])(` + amountWords + `)\s*(` + measureWords + `)\b`)
	measure  = regexp.MustCompile(`(?i)\b(` + measureWords + `)\b`)
	degrees  = regexp.MustCompile(`(?i)(\d{2,3})\s*(?:°|degrees?)?\s*(f|c|fahrenheit|celsius|centigrade)\b`)
)

const measureWords = `teaspoons?|tsps?|tablespoons?|tbsps?|cups?|fluid ounces?|fl oz|pints?|quarts?|milliliters?|ml|liters?|litres?|ounces?|oz|pounds?|lbs?|grams?|g|kilograms?|kilos?|kg|sticks?`

type unitSize struct {
	name   string
	size   float64 // in ml or g
	weight bool
}

func unitOf(s string) unitSize {
	s = strings.ToLower(s)
	for _, u := range []struct {
		starts string
		unitSize
	}{{"teaspoon", unitSize{"teaspoons", 4.929, false}}, {"tsp", unitSize{"teaspoons", 4.929, false}},
		{"tablespoon", unitSize{"tablespoons", 14.787, false}}, {"tbsp", unitSize{"tablespoons", 14.787, false}},
		{"cup", unitSize{"cups", 236.6, false}}, {"fl", unitSize{"fluid ounces", 29.57, false}}, {"pint", unitSize{"pints", 473.2, false}},
		{"quart", unitSize{"quarts", 946.4, false}}, {"milli", unitSize{"ml", 1, false}}, {"ml", unitSize{"ml", 1, false}}, {"lit", unitSize{"liters", 1000, false}},
		{"ounce", unitSize{"ounces", 28.35, true}}, {"oz", unitSize{"ounces", 28.35, true}}, {"pound", unitSize{"pounds", 453.6, true}}, {"lb", unitSize{"pounds", 453.6, true}},
		{"k", unitSize{"kg", 1000, true}}, {"stick", unitSize{"sticks", 113.4, true}}, {"g", unitSize{"grams", 1, true}}} {
		if strings.HasPrefix(s, u.starts) {
			return u.unitSize
		}
	}
	return unitSize{}
}

// cupGrams is what a cup weighs, for going from a volume to a weight.
var cupGrams = []struct {
	food  string
	grams float64
}{{"brown sugar", 213}, {"powdered sugar", 115}, {"sugar", 200}, {"almond flour", 96}, {"flour", 120}, {"peanut butter", 260}, {"butter", 227}, {"honey", 340},
	{"maple syrup", 320}, {"cocoa", 85}, {"oat", 90}, {"rice", 190}, {"quinoa", 175}, {"lentil", 195}, {"yogurt", 245}, {"milk", 242}, {"cream", 235},
	{"oil", 215}, {"broth", 237}, {"water", 237}, {"cornstarch", 125}, {"breadcrumb", 108}, {"parmesan", 90}}

// sums works out what a question asks to convert.
func sums(q string) []string {
	var out []string
	rest := q
	type have struct {
		n float64
		u unitSize
	}
	var from []have
	for _, m := range measured.FindAllStringSubmatch(q, -1) {
		if n := readAmount(m[1]); n > 0 {
			from = append(from, have{n, unitOf(m[2])})
			rest = strings.Replace(rest, m[0], " ", 1)
		}
	}
	food := " " + plan.FoodWords(q) + " "
	for _, m := range measure.FindAllString(rest, -1) {
		to := unitOf(m)
		for _, f := range from {
			if to == f.u {
				continue
			}
			size, about := f.n*f.u.size, ""
			if to.weight != f.u.weight {
				i := slices.IndexFunc(cupGrams, func(x struct {
					food  string
					grams float64
				}) bool {
					return strings.Contains(food, " "+plan.FoodWords(x.food)+" ")
				})
				if i < 0 {
					continue // it depends on the food
				}
				perMl := cupGrams[i].grams / 236.6
				if f.u.weight {
					size /= perMl
				} else {
					size *= perMl
				}
				about = " of " + cupGrams[i].food
			}
			n := size / to.size
			text := kitchen(n)
			if to.size == 1 { // g and ml: no fractions of those
				text = fmt.Sprintf("%.0f", n)
			}
			if s := fmt.Sprintf("%s %s%s is about %s %s.", kitchen(f.n), f.u.name, about, text, to.name); !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	for _, m := range degrees.FindAllStringSubmatch(q, -1) {
		n := readAmount(m[1])
		if strings.EqualFold(m[2][:1], "f") {
			out = append(out, fmt.Sprintf("%.0f F is %.0f C.", n, math.Round((n-32)/1.8)))
		} else {
			out = append(out, fmt.Sprintf("%.0f C is %.0f F.", n, math.Round(n*1.8+32)))
		}
	}
	return out
}

// facts are what is known for sure about a question, in a few lines.
func (c *cooking) facts(st plan.Settings, q string) []string {
	out := sums(q)
	text := " " + plan.FoodWords(q) + " "
	if asksDone.MatchString(q) {
		var foods []string
		for _, l := range c.now().Lines {
			foods = append(foods, strings.ToLower(l.Food))
		}
		all := text + strings.Join(foods, " | ")
		all = " " + plan.FoodWords(all) + " "
		broth := strings.NewReplacer(" chicken broth ", " ", " chicken stock ", " ", " beef broth ", " ", " beef stock ", " ").Replace(all)
		for _, d := range doneFacts {
			if strings.Contains(broth, " "+plan.FoodWords(d.food)+" ") && !slices.Contains(out, d.text) {
				out = append(out, d.text)
			}
		}
		if (plan.Recipe{Foods: foods, Features: plan.DescribeText(strings.Join(foods, ", "), "").Features}).HasFood("fish") {
			out = append(out, fishFact)
		}
	}
	for _, r := range rescues {
		if r.when.MatchString(q) {
			out = append(out, r.text)
		}
	}
	if say, _ := c.allergy(q); say != "" {
		out = append(out, say)
	}
	// Where the changes are ready-made, those say it all.
	if asksSwap.MatchString(q) && len(c.ready(st, q, "")) == 0 {
		n := 0
		for _, name := range swapNames {
			key := " " + plan.FoodWords(name) + " "
			if n == 3 || !strings.Contains(text, key) {
				continue
			}
			text = strings.ReplaceAll(text, key, " | ")
			var good []string
			for _, s := range swapFacts[name] {
				if !keptOut(st, s.to) {
					good = append(good, s.text)
				}
			}
			if len(good) > 0 {
				n++
				out = append(out, fmt.Sprintf("Instead of %s: %s.", name, strings.Join(good, "; or ")))
			}
		}
	}
	return out
}

func keptOut(st plan.Settings, foods []string) bool {
	for _, k := range st.KeepOuts() {
		if (plan.Recipe{Foods: foods, Features: plan.DescribeText(strings.Join(foods, ", "), "").Features}).HasFood(k) {
			return true
		}
	}
	return false
}
