package grocery

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"meal-planner/internal/kroger"
	"meal-planner/internal/plan"
)

// Need is how much of a food the week takes, in g, ml or pieces.
type Need struct {
	Grams, Ml, Pieces float64
	Unit              string  // what the pieces are: "can"; "" = the thing itself
	PerMl             float64 // about what a ml weighs, in g; 0 = as most foods
}

// perMl is what a ml of a food weighs, roughly: a cup of dill is next to
// nothing, and a cup of broth is a cup of water.
func perMl(food string) float64 {
	words := strings.Fields(food)
	if len(words) == 0 {
		return 0
	}
	switch last := words[len(words)-1]; {
	case driedToo[strings.TrimPrefix(food, "fresh ")] || last == "cilantro" || last == "parsley" || last == "mint" || last == "basil":
		return 0.1
	case last == "broth" || last == "milk" || last == "cream" || last == "sauce" || last == "juice" || last == "paste" || last == "yogurt":
		return 1
	case last == "rice" || last == "lentil" || last == "bean" || last == "chickpea" || last == "dal":
		return 0.8
	case last == "cheese" || cheeses[last]:
		return 0.45
	}
	return 0
}

func (l *line) need() Need {
	n := Need{PerMl: perMl(Plain(l.name))}
	for _, a := range l.amounts {
		switch a.kind {
		case mass:
			n.Grams += a.n
		case volume:
			n.Ml += a.n
		case count:
			n.Pieces, n.Unit = n.Pieces+up(a.n, 1), a.unit
		}
	}
	if n.Unit == "" && Plain(l.name) == "green onion" {
		n.Unit = "stalk" // sold by the bunch
	}
	return n
}

// Not something to cook with, whatever its name says.
var notFood = regexp.MustCompile(`(?i)\b(baby|pet|beauty|personal care|health|household|cleaning|candy|snacks?|garden|floral|vitamins?)\b`)

var category = map[string]string{"produce": "produce", "meat": "meat", "meat products": "meat", "seafood": "seafood", "dairy products": "dairy", "frozen foods": "frozen"}

// A shop's search gives anything that has the words: "coconut milk" finds
// coconut almond milk, "thai basil" spring rolls. So a product fits only when
// its name says it is that food, and what isn't understood doesn't fit: a
// wrong aisle is worse than none.
var (
	// What may follow the food in a product's name: packs, sizes, cuts.
	packWords = set(strings.Fields(`each ct count bag bottle can canned carton jar box tub pack package packet pk value family size big deal
		bunch clamshell container stick quart gallon half pint pound lb oz fl ounce net wt g ml kg l loose bulk organic fresh mild medium
		large small jumbo root shredded grated block wedge crumbled crumble chunk chunky sliced slice whole spear fillet portion boneless
		skinless bone in skin on spread super sweet fancy original classic natural premium leaf crown floret pod kernel salsa raw frozen
		peeled deveined tail off ea and shaker`)...)
	// What may stand between a food's words: "heavy whipping cream".
	betweenWords = set("whipping", "style", "baby", "whole", "fresh", "ripe", "organic", "golden", "smooth", "cut", "bone", "in", "skin", "on",
		"boneless", "skinless", "thin", "stir", "part", "skim", "milk")
	// Before the food these make it another one: almond milk, garlic bread.
	flavours = set("almond", "coconut", "oat", "soy", "cashew", "peanut", "chocolate", "vanilla", "buttermilk", "apple", "honey", "cinnamon",
		"pumpkin", "strawberry", "banana", "chipotle", "ranch", "bbq", "barbecue", "imitation", "flavor", "flavored", "vegan", "plant",
		"cooked", "breaded", "stuffed", "marinated", "seasoned", "pickled", "candied",
		"smoked", "nova", "lox", "instant", "ready", "microwave", "microwavable", "pasta", "shell", "macaroni", "mac", "meatless", "bean", "burger")
	otherKinds = map[string]map[string]bool{"onion": set("green", "spring", "red", "pearl", "crispy", "fried"), "potato": set("sweet"),
		"rice": set("cauliflower", "fried", "spanish", "yellow"), "pepper": set("banana"), "cream": set("ice", "sour")}
	// What else shops say of a food, before or after it.
	saysMore = map[string]map[string]bool{"tabasco": set("brand", "red", "pepper", "hot", "sauce"), "ghee": set("clarified", "butter"),
		"pickle": set("dill", "garlic"), "pocket": set("bread")}
	// Of a recipe's own wording, what changes which one you buy.
	matters = set("whole", "skim", "unsalted", "unsweetened", "boneless", "skinless")
	// Said of a food that the shop may just call by its last words.
	kindOf = set("japanese", "thai", "asian", "chinese", "italian", "english", "persian", "black", "red", "green", "yellow", "white", "purple", "dried")

	inBrackets = regexp.MustCompile(`\([^)]*\)`)
	aNumber    = regexp.MustCompile(`^\d`)
)

// lookup is a name to search a shop for, and the words that have to be there.
type lookup struct {
	Term  string
	food  []string
	extra []string
}

// Lookups lists the names to try for a food, the best first; none for what no
// shop has.
func Lookups(food string) []lookup {
	written := strings.Fields(plan.FoodWords(letters.Replace(inBrackets.ReplaceAllString(food, " "))))
	base := strings.TrimPrefix(Plain(food), "fresh ")
	words := strings.Fields(base)
	if len(words) == 0 || slices.Contains(written, "homemade") {
		return nil
	}
	var extra []string
	for _, w := range written {
		if matters[w] && !slices.Contains(strings.Fields(plan.FoodWords(base)), w) {
			extra = append(extra, w)
		}
	}
	name := func(ws []string) lookup {
		t := strings.Join(ws, " ")
		return lookup{strings.Join(append(slices.Clone(extra), t), " "), strings.Fields(plan.FoodWords(t)), extra}
	}
	out := []lookup{name(words)}
	if n := len(words); n > 1 && words[n-1] == "slice" {
		words = words[:n-1]
		out = append(out, name(words))
	}
	// Dried chickpeas aren't canned ones: that word has to be in the name, or
	// nothing else is.
	// And "chili" by itself is the stew.
	if len(words) > 1 && kindOf[words[0]] && words[1] != "chili" && (words[0] != "dried" || len(words) > 2) {
		out = append(out, name(words[1:]))
	}
	return out
}

// fits: is this product that food?
func (l lookup) fits(product string) bool {
	words := strings.Fields(strings.ReplaceAll(plan.FoodWords(letters.Replace(strings.ToLower(product))), "garbanzo bean", "chickpea"))
	for _, x := range l.extra {
		if !slices.Contains(words, x) {
			return false
		}
	}
	last := l.food[len(l.food)-1]
	for at, w := range words {
		if w != last {
			continue
		}
		start, ok := at, true
		for i := len(l.food) - 2; i >= 0 && ok; i-- {
			start--
			for start >= 0 && words[start] != l.food[i] && betweenWords[words[start]] {
				start--
			}
			ok = start >= 0 && words[start] == l.food[i]
		}
		if !ok {
			continue
		}
		for _, w := range words[:start] {
			// "Lemon Basil": by its name another food, or with another in it.
			if !saysMore[last][w] && !slices.Contains(l.food, w) && (flavours[w] || otherKinds[last][w] || produce[w] || driedToo[w] || meats[w]) {
				ok = false
			}
		}
		for _, w := range words[at+1:] {
			if !packWords[w] && !aNumber.MatchString(w) && !(cheeses[last] && (w == "cheese" || w == "part" || w == "skim" || w == "milk")) && !(w == "pepper" && chilies[last]) &&
				!saysMore[last][w] && !slices.Contains(l.food, w) {
				ok = false
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// Fitting keeps the products that are the food, from the right part of the
// shop if there are any there.
func Fitting(l lookup, aisle string, found []kroger.Product) []kroger.Product {
	var right, other []kroger.Product
	for _, p := range found {
		cats := strings.ToLower(strings.Join(p.Categories, " "))
		if strings.HasSuffix(l.Term, "coconut milk") && strings.Contains(cats, "dairy") {
			continue // the one to drink; recipes mean the can
		}
		if !p.InStore || p.Cents == 0 || notFood.MatchString(cats) || !l.fits(p.Name) {
			continue
		}
		switch c := category[aisle]; {
		case c == "" || strings.Contains(cats, c):
			right = append(right, p)
		case c != "produce" || strings.Contains(cats, "frozen"): // fresh spinach isn't a can of it
			other = append(other, p)
		}
	}
	if len(right) == 0 {
		right = other
	}
	return right[:min(len(right), 15)]
}

// Cheapest is the product that costs least for what is needed, not for its
// weight: one lemon isn't a bag of them.
func Cheapest(n Need, fitting []kroger.Product) (kroger.Product, bool) {
	var best kroger.Product
	least := 0
	for _, p := range fitting {
		if c, _ := Cost(n, p); best.Name == "" || c < least {
			best, least = p, c
		}
	}
	return best, best.Name != ""
}

var sizeRE = regexp.MustCompile(`(?i)([\d./]+)\s*(fl\.? ?oz|oz|lbs?|gal|qt|pt|ml|l|kg|g|ct|each|ea|pk|bunch)\b`)

// size reads what's in a pack: "2 lb", "12 ct / 16 oz".
func size(s string) Need {
	var n Need
	for _, m := range sizeRE.FindAllStringSubmatch(s, -1) {
		top, under, half := strings.Cut(m[1], "/") // "1/2 gal"
		q, err := strconv.ParseFloat(top, 64)
		if d, bad := strconv.ParseFloat(under, 64); half && bad == nil && d > 0 {
			q /= d
		}
		if err != nil || q <= 0 {
			continue
		}
		switch u := strings.ToLower(strings.NewReplacer(".", "", " ", "").Replace(m[2])); u {
		case "floz":
			n.Ml = q * mlPerFlOz
		case "oz":
			n.Grams = q * gPerOz
		case "lb", "lbs":
			n.Grams = q * gPerLb
		case "gal":
			n.Ml = q * 16 * mlPerCup
		case "qt":
			n.Ml = q * 4 * mlPerCup
		case "pt":
			n.Ml = q * 2 * mlPerCup
		case "ml":
			n.Ml = q
		case "l":
			n.Ml = q * 1000
		case "g":
			n.Grams = q
		case "kg":
			n.Grams = q * 1000
		default:
			n.Pieces = q
		}
	}
	return n
}

// gramsPerMl is for comparing cups with a pack's weight: about right for
// what is sold by weight and measured in cups.
const gramsPerMl = 0.6

// Cost is roughly what a need costs, in cents, and how many packs that is (0:
// it's sold by weight). Without a size to go by, one pack will do.
func Cost(n Need, p kroger.Product) (cents, packs int) {
	if p.ByWeight {
		lb := 1.0
		if n.Grams > 0 {
			lb = n.Grams / gPerLb
		}
		return int(math.Round(lb * float64(p.Cents))), 0
	}
	s := size(p.Size)
	take := 1.0
	switch {
	case s.Grams > 0 && n.Grams+n.Ml > 0:
		per := n.PerMl
		if per == 0 {
			per = gramsPerMl
		}
		take = (n.Grams + n.Ml*per) / s.Grams
	case s.Ml > 0 && n.Grams+n.Ml > 0:
		take = (n.Ml + n.Grams) / s.Ml
	case n.Unit == "clove" && s.Pieces > 0:
		take = n.Pieces / 10 / s.Pieces // garlic, by the head
	case n.Pieces > 0 && s.Pieces > 0 && n.Unit == "":
		take = n.Pieces / s.Pieces
	case n.Pieces > 0 && s.Pieces == 0 && s.Grams > 0 && n.Unit != "clove" && n.Unit != "stalk" && n.Unit != "sprig" && n.Unit != "slice" && n.Unit != "" ||
		n.Pieces > 0 && s == Need{}:
		take = n.Pieces // cans, jars and packets
	}
	packs = max(1, int(math.Ceil(take-0.05)))
	return packs * p.Cents, packs
}

// Dollars writes cents as people do.
func Dollars(cents int) string { return fmt.Sprintf("$%d.%02d", cents/100, cents%100) }

// OnShelf adds to an item where it is and which product to take. What it
// costs is for whoever plans, not for the list.
func (it Item) OnShelf(p kroger.Product) (Item, int) {
	cents, packs := Cost(it.Need, p)
	it.Shelf, it.Found = p.Aisle, "About "+Dollars(cents)+": "+p.Name
	if p.Size != "" {
		it.Found += ", " + p.Size
	}
	if packs > 1 {
		it.Found += fmt.Sprintf(" (%d of them)", packs)
	}
	if at := tableNumber.ReplaceAllString(p.Aisle, ""); at != "" {
		it.Title = at + " · " + it.Title
	}
	if name := productName(p.Name); !strings.EqualFold(name, it.Food) {
		it.Title += " · " + name
	}
	return it, cents
}

var (
	// "Produce table 3" is where the vegetables are.
	tableNumber = regexp.MustCompile(`(?i) table \d+$`)
	packSize    = regexp.MustCompile(`(?i)[\s,-]+(\d[\d./]*\s*(fl\.? ?oz\.?|oz|ounces?|lbs?|ct|g|ml|l)\b.*|each)$`)
)

// productName is a product's name without marks and its size.
func productName(s string) string {
	s = strings.Join(strings.Fields(strings.NewReplacer("®", "", "™", "").Replace(s)), " ")
	if short := packSize.ReplaceAllString(s, ""); short != "" {
		s = short
	}
	return s
}

var aisleNumber = regexp.MustCompile(`(?i)^aisle (\d+)$`)

// The parts of the shop by the names it uses, in the order of aisles.
var departments = []struct{ word, aisle string }{{"produce", "produce"}, {"fruit", "produce"}, {"vegetable", "produce"}, {"seafood", "seafood"},
	{"meat", "meat"}, {"dairy", "dairy products"}, {"frozen", "frozen foods"}}

// Walk puts items in the order of a walk through the shop: the vegetables,
// the numbered aisles, then what stands along the walls and what is cold.
func Walk(items []Item) {
	at := func(it Item) (int, int, string) {
		if m := aisleNumber.FindStringSubmatch(it.Shelf); m != nil {
			n, _ := strconv.Atoi(m[1])
			return 1, n, ""
		}
		if it.Food == "" {
			return 3, 0, "" // copied text, and what to check at home
		}
		aisle := it.Aisle
		for _, d := range departments {
			if strings.Contains(strings.ToLower(it.Shelf), d.word) {
				aisle = d.aisle
				break
			}
		}
		if r := aisleRank(aisle); r > 0 {
			return 2, r, ""
		}
		return 0, 0, it.Shelf
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, x, s := at(items[i])
		b, y, t := at(items[j])
		if a != b {
			return a < b
		}
		if x != y {
			return x < y
		}
		return s < t
	})
}
