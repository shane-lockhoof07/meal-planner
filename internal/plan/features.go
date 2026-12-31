// Package plan decides what to eat when. It is all rules and arithmetic: the
// model's picks come in as a wish, and leave as a plan that keeps the rules.
package plan

import (
	"regexp"
	"strconv"
	"strings"

	"meal-planner/internal/mealie"
)

// Recipe is what planning needs to know about a recipe.
type Recipe struct {
	ID, Slug, Name string
	Servings       float64 // 0 = not written down
	Minutes        int     // 0 = not written down
	Features       map[string]bool
	Protein, Grain string
	Staples        []string // what of it can be cooked ahead: see StapleOf
	Foods          []string // lower case
	Labels         []string // categories and tags, lower case
	Unparsed       int      // ingredient lines Mealie hasn't split up
	DaysAgo        int      // since it was last planned; 0 = not lately
	Suggested      bool     // a new one, on trial
	Buys           []Buy    // what it puts on the grocery list
	Of             string   // the recipe this is a version of; "" = none
	Prep           []Prep   // what to start ahead, in the recipe's order
	Taste          Taste    // what they said about it
	Lines          []Line   // the ingredients, for what is kept out
	Kept           Kept     // what the household's rules say of them
}

// Dish is the same for a recipe and its versions: eating the one is eating
// the other.
func (r Recipe) Dish() string {
	if r.Of != "" {
		return r.Of
	}
	return r.ID
}

// Features a target, preference or aversion can name.
var Features = []string{"fish", "oily_fish", "legumes", "poultry", "red_meat", "processed_meat",
	"vegetables", "whole_grain", "refined_grain", "added_sugar"}

func KnownFeature(f string) bool {
	for _, x := range Features {
		if x == f {
			return true
		}
	}
	return false
}

func words(s string) *regexp.Regexp {
	return regexp.MustCompile(`\b(` + s + `)(s|es)?\b`)
}

var (
	// Made from something, but not a helping of it.
	derived = words(`broth|stock|sauce|bouillon|paste|powder|seasoning|juice|oil|vinegar|extract|flavoring|dressing`)

	oily       = words(`salmon|trout|sardine|mackerel|herring|anchovy|anchovies|arctic char`)
	fish       = words(`fish|cod|tilapia|halibut|tuna|snapper|haddock|sea bass|mahi|sole|catfish|swordfish|pollock`)
	shellfish  = words(`shrimp|prawn|crab|scallop|mussel|clam|lobster|squid`)
	poultry    = words(`chicken|turkey|duck`)
	beef       = words(`beef|steak|brisket|veal|sirloin|chuck roast|short rib`)
	pork       = words(`pork|ham hock`)
	lamb       = words(`lamb|mutton|goat|bison|venison`)
	processed  = words(`bacon|sausage|salami|pepperoni|ham|prosciutto|chorizo|hot dog|pancetta|deli meat|bologna`)
	soy        = words(`tofu|tempeh|edamame`)
	legume     = words(`bean|lentil|chickpea|garbanzo|split pea|black-eyed pea|hummus`)
	notLegume  = words(`green bean|string bean|vanilla bean|coffee bean|cocoa bean|bean sprout`)
	egg        = words(`egg`)
	notEgg     = words(`egg noodle|egg white|egg yolk|egg wash`)
	vegetable  = words(`broccoli|broccolini|spinach|kale|chard|cabbage|carrot|cauliflower|zucchini|squash|pumpkin|bell pepper|asparagus|brussels sprout|eggplant|aubergine|tomato|tomatoes|cucumber|lettuce|arugula|beet|celery|fennel|green bean|pea|mushroom|leek|sweet potato|sweet potatoes|okra|artichoke|bok choy|radish|collard green|salad green|mixed green|corn|avocado`)
	wholeGrain = words(`brown rice|wild rice|quinoa|farro|bulgur|barley|millet|oat|whole[- ]wheat[a-z ]*|whole[- ]grain[a-z ]*|buckwheat|soba noodle`)
	refined    = words(`white rice|jasmine rice|basmati rice|sushi rice|pasta|spaghetti|penne|linguine|fettuccine|macaroni|rigatoni|orzo|couscous|noodle|flour tortilla|baguette|white bread|pizza dough|gnocchi`)
	sugar      = words(`sugar|honey|corn syrup|maple syrup|agave nectar|molasses|sweet chili sauce`)
)

// The order matters: the first that matches names the main ingredient.
var proteins = []struct {
	name string
	re   *regexp.Regexp
}{{"salmon", words("salmon")}, {"fish", oily}, {"fish", fish}, {"shellfish", shellfish}, {"chicken", words("chicken")},
	{"turkey", words("turkey")}, {"beef", beef}, {"pork", pork}, {"lamb", lamb}, {"sausage", processed}, {"tofu", soy},
	{"lentils", words("lentil")}, {"chickpeas", words("chickpea|garbanzo")}, {"beans", legume}, {"eggs", egg}}

var grains = []struct {
	name string
	re   *regexp.Regexp
}{{"quinoa", words("quinoa")}, {"farro", words("farro|bulgur|barley")}, {"noodles", words("noodle|ramen|udon|soba")}, {"rice", words("rice")},
	{"pasta", words("pasta|spaghetti|penne|linguine|fettuccine|macaroni|rigatoni|orzo|gnocchi|lasagna|tortellini|ravioli")},
	{"couscous", words("couscous")}, {"tortillas", words("tortilla|taco shell")}, {"potatoes", words("potato|potatoes")},
	{"bread", words("bread|pita|naan|bun|baguette")}}

// Describe works out a recipe's features from its ingredients.
func Describe(r mealie.Recipe) Recipe {
	out := Recipe{ID: r.ID, Slug: r.Slug, Name: strings.TrimSpace(r.Name), Servings: r.Servings, Features: map[string]bool{}}
	out.Minutes = minutes(r)
	for _, l := range append(append([]mealie.Organizer{}, r.Categories...), r.Tags...) {
		out.Labels = append(out.Labels, strings.ToLower(strings.TrimSpace(l.Name)))
	}
	out.Lines = LinesOf(r)
	for _, in := range r.Ingredients {
		name := ""
		if in.Food != nil {
			name = in.Food.Name
		}
		if strings.TrimSpace(name) == "" {
			name = firstOf(in.Display, in.OriginalText, in.Note)
			if name == "" {
				continue
			}
			out.Unparsed++
		}
		name = strings.ToLower(strings.TrimSpace(name))
		out.Foods = append(out.Foods, name)
		if sugar.MatchString(name) && muchSugar(in) {
			out.Features["added_sugar"] = true
		}
	}
	out.features(out.Foods)
	out.Staples = staplesIn(out.Foods)
	var steps, lines []string
	for _, s := range r.Instructions {
		steps = append(steps, s.Text)
	}
	for _, in := range r.Ingredients {
		lines = append(lines, firstOf(in.Display, in.OriginalText, in.Note))
	}
	out.Prep = ReadPrep(steps, lines)
	return out
}

// LinesOf lists a recipe's ingredients as they're written.
func LinesOf(r mealie.Recipe) []Line {
	var out []Line
	for _, in := range r.Ingredients {
		var l Line
		if in.Food != nil {
			l.Food, l.Note = strings.TrimSpace(mealie.Unmarked(in.Food.Name)), strings.TrimSpace(in.Note)
		}
		if l.Food == "" {
			l.Food = firstOf(mealie.Unmarked(in.Display), mealie.Unmarked(in.OriginalText), mealie.Unmarked(in.Note))
			l.Note = ""
		}
		if in.Referenced != nil {
			l.Recipe = in.Referenced.ID
		}
		if l.Food != "" || l.Recipe != "" {
			out = append(out, l)
		}
	}
	return out
}

// DescribeText guesses from a title and summary alone, to rank recipes that
// haven't been imported yet.
func DescribeText(title, summary string) Recipe {
	out := Recipe{Name: title, Features: map[string]bool{}}
	out.features([]string{strings.ToLower(title), strings.ToLower(summary)})
	return out
}

func (r *Recipe) features(foods []string) {
	veg := map[string]bool{}
	for _, f := range foods {
		for _, v := range vegetable.FindAllString(f, -1) {
			if !derived.MatchString(f) {
				veg[v] = true
			}
		}
		set := func(name string, res ...*regexp.Regexp) {
			for _, re := range res {
				if re.MatchString(f) {
					r.Features[name] = true
				}
			}
		}
		set("whole_grain", wholeGrain)
		if !wholeGrain.MatchString(f) {
			set("refined_grain", refined)
		}
		for _, g := range grains {
			if r.Grain == "" && g.re.MatchString(f) && !strings.Contains(f, "vinegar") && !strings.Contains(f, "bread crumb") && !strings.Contains(f, "breadcrumb") {
				r.Grain = g.name
			}
		}
		if derived.MatchString(f) {
			continue
		}
		set("oily_fish", oily)
		set("fish", oily, fish, shellfish)
		set("poultry", poultry)
		set("red_meat", beef, pork, lamb)
		set("processed_meat", processed)
		if soy.MatchString(f) || legume.MatchString(notLegume.ReplaceAllString(f, "")) {
			r.Features["legumes"] = true
		}
	}
	if len(veg) >= 2 {
		r.Features["vegetables"] = true
	}
	for _, p := range proteins {
		for _, f := range foods {
			if derived.MatchString(f) {
				continue
			}
			f = notEgg.ReplaceAllString(notLegume.ReplaceAllString(f, ""), "")
			if p.re.MatchString(f) {
				r.Protein = p.name
				return
			}
		}
	}
}

// muchSugar: a spoonful in a sauce is nothing to avoid; a quarter cup is.
func muchSugar(in mealie.Ingredient) bool {
	if in.Quantity == nil || in.Unit == nil {
		return false
	}
	switch strings.ToLower(in.Unit.Name) {
	case "cup":
		return *in.Quantity >= 0.25
	case "tablespoon":
		return *in.Quantity >= 4
	}
	return false
}

var notMain = words(`dessert|breakfast|brunch|snack|drink|beverage|cocktail|smoothie|side|side dish|sides|sauce|dressing|dip|condiment|baking|bread|appetizer|starter|sweet|cookie|cake|candy|jam`)

// IsMain: can this be a meal? Recipes without a category are given the
// benefit of the doubt.
func (r Recipe) IsMain() bool {
	for _, l := range r.Labels {
		if l == "lunch" || l == "dinner" || l == "main" || strings.HasPrefix(l, "main ") || l == "entree" {
			return true
		}
	}
	for _, l := range r.Labels {
		if notMain.MatchString(l) {
			return false
		}
	}
	return true
}

func (r Recipe) has(label string) bool {
	for _, l := range r.Labels {
		if l == label {
			return true
		}
	}
	return false
}

var sweetTitle = words(`dessert|cookie|cake|cupcake|brownie|pie|muffin|pancake|waffle|smoothie|cocktail|latte|granola|fudge|candy|candies|frosting|ice cream|cheesecake|scone|biscotti|pizzelle|pudding|oatmeal|oats|bread|roll|donut|doughnut|bar|bites|bliss bites|ball|blossom|truffle|bark|tart|crisp|cobbler|margarita|punch|mocktail|lemonade|tea|coffee|jam|dip|dressing|marinara|sauce|charcuterie|appetizer|side dish|mashed|poached pear|baked brie|eggnog|syrup`)
var notARecipe = words(`meal plan|gift|guide|how to|best|cuts for|ideas|recipes|giveaway|review|roundup|menu|memory|news|favorites|tips`)
var countTitle = regexp.MustCompile(`^\d+\+? `)
var countIsFine = regexp.MustCompile(`(?i)^\d+[- ](minute|ingredient|pot|pan|bowl|bean)`)

// LooksLikeMain judges a post by its title, before importing anything.
func LooksLikeMain(title string) bool {
	t := strings.ToLower(title)
	return !sweetTitle.MatchString(t) && !notARecipe.MatchString(t) && (!countTitle.MatchString(t) || countIsFine.MatchString(t))
}

var hm = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(h|hr|hour|m|min|minute)`)

func minutes(r mealie.Recipe) int {
	if r.TotalSeconds != nil && *r.TotalSeconds > 0 {
		return (*r.TotalSeconds + 59) / 60
	}
	if n := parseMinutes(r.TotalTime); n > 0 {
		return n
	}
	return parseMinutes(r.PrepTime) + parseMinutes(r.PerformTime)
}

func parseMinutes(s string) int {
	total := 0.0
	for _, m := range hm.FindAllStringSubmatch(s, -1) {
		n, _ := strconv.ParseFloat(m[1], 64)
		if strings.HasPrefix(strings.ToLower(m[2]), "h") {
			n *= 60
		}
		total += n
	}
	return int(total)
}

func firstOf(xs ...string) string {
	for _, x := range xs {
		if x = strings.TrimSpace(x); x != "" {
			return x
		}
	}
	return ""
}
