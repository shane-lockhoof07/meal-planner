package grocery

import (
	"fmt"
	"html"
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
	Unit              string // what the pieces are: "can"; "" = the thing itself
}

func (l *line) need() Need {
	var n Need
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
	return n
}

// Not something to cook with, whatever its name says.
var notFood = regexp.MustCompile(`(?i)\b(baby|pet|beauty|personal care|health|household|cleaning|candy|snacks?|garden|floral|vitamins?)\b`)

var category = map[string]string{"produce": "produce", "meat": "meat", "meat products": "meat", "seafood": "seafood", "dairy products": "dairy", "frozen foods": "frozen"}

// Pick chooses the product somebody would take for a food: one whose name has
// all of the food's words and few others, from the right part of the shop,
// and of those the cheapest for what's in it. False: none fits.
func Pick(food, aisle string, found []kroger.Product) (kroger.Product, bool) {
	want := strings.Fields(plan.FoodWords(food))
	type choice struct {
		p     kroger.Product
		extra int
		right bool
	}
	var all []choice
	for _, p := range found {
		words := strings.Fields(plan.FoodWords(p.Name))
		if !p.InStore || p.Cents == 0 || notFood.MatchString(strings.Join(p.Categories, " ")) ||
			slices.ContainsFunc(want, func(w string) bool { return !slices.Contains(words, w) }) {
			continue
		}
		c := category[aisle]
		all = append(all, choice{p, len(words) - len(want), c == "" || strings.Contains(strings.ToLower(strings.Join(p.Categories, " ")), c)})
	}
	if len(all) == 0 {
		return kroger.Product{}, false
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].right != all[j].right {
			return all[i].right
		}
		return all[i].extra < all[j].extra
	})
	best := all[0]
	for _, x := range all[1:] {
		// A word or two more is a brand or a size.
		if x.right != all[0].right || x.extra > all[0].extra+2 {
			break
		}
		if a, b := unitPrice(x.p), unitPrice(best.p); a > 0 && b > 0 && a < b {
			best = x
		}
	}
	return best.p, true
}

var sizeRE = regexp.MustCompile(`(?i)([\d.]+)\s*(fl\.? ?oz|oz|lbs?|gal|qt|pt|ml|l|kg|g|ct|each|ea|pk|bunch)\b`)

// size reads what's in a pack: "2 lb", "12 ct / 16 oz".
func size(s string) Need {
	var n Need
	for _, m := range sizeRE.FindAllStringSubmatch(s, -1) {
		q, err := strconv.ParseFloat(m[1], 64)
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

func unitPrice(p kroger.Product) float64 {
	if p.ByWeight {
		return float64(p.Cents) / gPerLb
	}
	s := size(p.Size)
	if s.Grams > 0 {
		return float64(p.Cents) / s.Grams
	}
	if s.Ml > 0 {
		return float64(p.Cents) / s.Ml
	}
	return 0
}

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
	case n.Grams > 0 && s.Grams > 0:
		take = n.Grams / s.Grams
	case n.Ml > 0 && s.Ml > 0:
		take = n.Ml / s.Ml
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

// OnShelf adds to an item where it is and about what it costs.
func (it Item) OnShelf(p kroger.Product, shop string) (Item, int) {
	cents, packs := Cost(it.Need, p)
	about := "About " + Dollars(cents) + " at " + shop + ": " + p.Name
	if p.Size != "" {
		about += ", " + p.Size
	}
	if packs > 1 {
		about += fmt.Sprintf(" (%d of them)", packs)
	}
	it.Shelf = p.Aisle
	if p.Aisle != "" {
		it.Title = p.Aisle + " · " + it.Title
	}
	it.HTML += "<p>" + html.EscapeString(about) + "</p>"
	return it, cents
}

var aisleNumber = regexp.MustCompile(`(?i)^aisle (\d+)$`)

// Walk puts items in the order of a walk through the shop: the vegetables,
// the numbered aisles, then what stands along the walls and what is cold.
func Walk(items []Item) {
	at := func(it Item) (int, int) {
		if m := aisleNumber.FindStringSubmatch(it.Shelf); m != nil {
			n, _ := strconv.Atoi(m[1])
			return 1, n
		}
		if it.Food == "" {
			return 3, 0 // copied text, and what to check at home
		}
		if r := aisleRank(it.Aisle); r > 0 {
			return 2, r
		}
		return 0, 0
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, x := at(items[i])
		b, y := at(items[j])
		if a != b {
			return a < b
		}
		return x < y
	})
}
