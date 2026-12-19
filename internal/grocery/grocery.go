// Package grocery turns a week's recipes into a shopping list. Arithmetic
// only: the same plan always gives the same list.
package grocery

import (
	"fmt"
	"html"
	"math"
	"sort"
	"strings"
	"time"

	"meal-planner/internal/mealie"
)

// Meal is one planned recipe.
type Meal struct {
	Date   time.Time
	Type   string // lunch, dinner...
	Recipe string // its name
	Scale  float64
	Lines  []mealie.Ingredient
}

// Item is one task on the list. Key stays the same from run to run.
type Item struct {
	Key, Title, HTML string
}

type kind int

const (
	none   kind = iota // "to taste": no amount
	volume             // ml
	mass               // g
	count              // pieces, or a unit that can't be converted
)

type amount struct {
	kind kind
	unit string // for count: "" or the unit's name
	n    float64
}

type line struct {
	key, name, aisle string
	unparsed         bool
	onHand           bool
	amounts          []amount
	uses             []string // "Sun dinner, Fish tacos: 1 lb"
	freeze           bool
	cooked           bool     // some recipe wants it cooked already
	days             []string // "Sun", "Mon"
}

const (
	mlPerCup  = 236.588
	mlPerFlOz = 29.5735
	gPerLb    = 453.592
	gPerOz    = 28.3495
)

var standard = map[string]amount{
	"fluid_ounce": {volume, "", mlPerFlOz}, "cup": {volume, "", mlPerCup},
	"milliliter": {volume, "", 1}, "liter": {volume, "", 1000},
	"ounce": {mass, "", gPerOz}, "pound": {mass, "", gPerLb},
	"gram": {mass, "", 1}, "kilogram": {mass, "", 1000},
}

// The order of a walk through a shop, by Mealie's default labels.
var aisles = []string{"produce", "meat", "meat products", "seafood", "dairy products", "baked goods", "grains",
	"canned goods", "condiments", "health foods", "baking", "oils", "spices", "snacks", "sweets", "beverages",
	"alcohol", "frozen foods", "household", "other"}

func aisleRank(a string) int {
	for i, x := range aisles {
		if x == a {
			return i
		}
	}
	return len(aisles)
}

// Build adds everything up. People keep some things at home: those come as
// one last item to check rather than one each.
func Build(week time.Time, meals []Meal) []Item {
	lines := map[string]*line{}
	for _, m := range meals {
		for _, in := range m.Lines {
			add(lines, week, m, in)
		}
	}
	var buy, check []*line
	for _, l := range lines {
		if l.athome() {
			check = append(check, l)
		} else {
			buy = append(buy, l)
		}
	}
	order(buy)
	order(check)

	tag := "<p>Week of " + week.Format("Jan 2") + "</p>"
	var out []Item
	for _, l := range buy {
		h := list(l.uses)
		if l.freeze {
			h += "<p>Some of it is for Wednesday or later: freeze that part, and thaw it in the fridge the day before.</p>"
		}
		out = append(out, Item{Key: l.key, Title: l.title(), HTML: h + tag})
	}
	if len(check) > 0 {
		var names []string
		for _, l := range check {
			names = append(names, l.title())
		}
		out = append(out, Item{Key: "check", Title: fmt.Sprintf("Check at home: %s", plural(float64(len(check)), "thing")), HTML: list(names) + tag})
	}
	return out
}

// Staples lists what several of the meals need cooked: meat, grains and beans
// used in at least two of them, and whatever a recipe wants cooked already.
func Staples(week time.Time, meals []Meal) []string {
	lines := map[string]*line{}
	for _, m := range meals {
		for _, in := range m.Lines {
			add(lines, week, m, in)
		}
	}
	var pick []*line
	for _, l := range lines {
		if !l.unparsed && (l.cooked || (len(l.days) >= 2 && (l.aisle == "meat" || l.aisle == "grains"))) {
			pick = append(pick, l)
		}
	}
	order(pick)
	var out []string
	for _, l := range pick {
		out = append(out, l.title()+" ("+strings.Join(l.days, ", ")+")")
	}
	return out
}

func order(ls []*line) {
	sort.Slice(ls, func(i, j int) bool {
		a, b := ls[i], ls[j]
		if a.unparsed != b.unparsed {
			return b.unparsed
		}
		if x, y := aisleRank(a.aisle), aisleRank(b.aisle); x != y {
			return x < y
		}
		if a.name != b.name {
			return a.name < b.name
		}
		return a.key < b.key
	})
}

func list(xs []string) string {
	var b strings.Builder
	b.WriteString("<ul>")
	for _, x := range xs {
		b.WriteString("<li><p>" + html.EscapeString(x) + "</p></li>")
	}
	return b.String() + "</ul>"
}

func add(lines map[string]*line, week time.Time, m Meal, in mealie.Ingredient) {
	scale := m.Scale
	if scale <= 0 {
		scale = 1
	}
	use := m.Date.Format("Mon") + " " + m.Type + ", " + m.Recipe
	if in.Food == nil || strings.TrimSpace(in.Food.Name) == "" {
		// Mealie hasn't split this line into amount and food: copy it as it is.
		text := first(mealie.Unmarked(in.Display), mealie.Unmarked(in.OriginalText), mealie.Unmarked(in.Note))
		if text == "" {
			return
		}
		if scale != 1 {
			text += " (×" + number(scale) + ")"
		}
		key := "text:" + strings.ToLower(text)
		l := lines[key]
		if l == nil {
			l = &line{key: key, name: text, unparsed: true}
			lines[key] = l
		}
		l.uses = append(l.uses, use)
		return
	}
	name := strings.ToLower(strings.TrimSpace(in.Food.Name))
	if water[name] {
		return
	}
	a := toAmount(in, scale)
	written := a
	key, cooked := in.Food.ID, isCooked(name, in.Note)
	if cooked {
		if raw, ok := uncooked(name, a); ok {
			a = raw
		} else {
			key += ":cooked" // buy it cooked, or work it out yourself
		}
	}
	l := lines[key]
	if l == nil {
		l = &line{key: key, name: strings.TrimSpace(in.Food.Name), onHand: len(in.Food.OnHand) > 0}
		if cooked {
			l.name = strings.TrimSpace(strings.TrimPrefix(name, "cooked "))
			if strings.HasSuffix(key, ":cooked") {
				l.name += " (cooked)"
			}
		}
		if in.Food.Label != nil {
			l.aisle = strings.ToLower(strings.TrimSpace(in.Food.Label.Name))
		}
		lines[key] = l
	}
	l.add(a)
	l.cooked = l.cooked || cooked
	if day := m.Date.Format("Mon"); len(l.days) == 0 || l.days[len(l.days)-1] != day {
		l.days = append(l.days, day)
	}
	if s := show(written); s != "" {
		use += ": " + s
	}
	if n := strings.TrimSpace(in.Note); n != "" {
		use += " (" + n + ")"
	}
	l.uses = append(l.uses, use)
	if (l.aisle == "meat" || l.aisle == "seafood") && !m.Date.Before(week.AddDate(0, 0, 3)) {
		l.freeze = true
	}
}

var water = map[string]bool{"water": true, "ice": true, "ice water": true, "hot water": true, "cold water": true,
	"warm water": true, "boiling water": true, "ice cube": true}

func toAmount(in mealie.Ingredient, scale float64) amount {
	if in.Quantity == nil || *in.Quantity <= 0 {
		return amount{}
	}
	n := *in.Quantity * scale
	if in.Unit == nil || in.Unit.Name == "" {
		return amount{count, "", n}
	}
	if s, ok := standard[in.Unit.StandardUnit]; ok && in.Unit.StandardQuantity > 0 {
		return amount{s.kind, "", n * in.Unit.StandardQuantity * s.n}
	}
	return amount{count, strings.ToLower(in.Unit.Name), n}
}

func (l *line) add(a amount) {
	if a.kind == none {
		return
	}
	for i := range l.amounts {
		if l.amounts[i].kind == a.kind && l.amounts[i].unit == a.unit {
			l.amounts[i].n += a.n
			return
		}
	}
	l.amounts = append(l.amounts, a)
	sort.Slice(l.amounts, func(i, j int) bool {
		x, y := l.amounts[i], l.amounts[j]
		if x.kind != y.kind {
			return x.kind > y.kind
		}
		return x.unit < y.unit
	})
}

// athome: seasonings, oils and baking goods, anything marked "on hand" in
// Mealie, and small amounts of a condiment. Fresh herbs are sold by the
// bunch or sprig, so those are bought.
func (l *line) athome() bool {
	if l.unparsed {
		return false
	}
	if l.onHand {
		return true
	}
	vol, onlyVolume := 0.0, true
	for _, a := range l.amounts {
		switch {
		case a.kind == count && (a.unit == "bunch" || a.unit == "sprig" || a.unit == "stalk" || a.unit == "head"):
			return false
		case a.kind == volume:
			vol += a.n
		default:
			onlyVolume = false
		}
	}
	switch l.aisle {
	case "spices", "oils", "baking":
		return true
	case "condiments":
		return onlyVolume && vol <= mlPerCup/4+0.1
	}
	return false
}

func (l *line) title() string {
	name := l.name
	if r := []rune(name); len(r) > 0 {
		name = strings.ToUpper(string(r[0])) + string(r[1:])
	}
	var parts []string
	for _, a := range l.amounts {
		parts = append(parts, show(a))
	}
	if len(parts) == 0 {
		return name
	}
	return name + ", " + strings.Join(parts, " + ")
}

// show writes an amount the way you'd shop for it, always rounded up.
func show(a amount) string {
	switch a.kind {
	case volume:
		cups, tbsp := a.n/mlPerCup, a.n/(mlPerCup/16)
		switch {
		case cups >= 0.249:
			return plural(up(cups, 4), "cup")
		case tbsp >= 0.99:
			return number(up(tbsp, 2)) + " tbsp"
		default:
			return number(up(tbsp*3, 4)) + " tsp"
		}
	case mass:
		if lb := a.n / gPerLb; lb >= 0.99 {
			return number(up(lb, 4)) + " lb"
		}
		return number(up(a.n/gPerOz, 1)) + " oz"
	case count:
		n := up(a.n, 1)
		if a.unit == "" {
			return number(n)
		}
		return plural(n, a.unit)
	}
	return ""
}

// up rounds up to 1/parts, forgiving the dust conversions leave.
func up(n, parts float64) float64 { return math.Max(math.Ceil(n*parts-0.02), 1) / parts }

func plural(n float64, unit string) string {
	s := number(n) + " " + unit
	if n <= 1 {
		return s
	}
	if strings.HasSuffix(unit, "ch") || strings.HasSuffix(unit, "sh") || strings.HasSuffix(unit, "s") {
		return s + "es"
	}
	return s + "s"
}

func number(n float64) string {
	whole := math.Floor(n + 0.005)
	if n-whole < 0.005 {
		return fmt.Sprintf("%.0f", whole)
	}
	frac := map[int]string{25: "1/4", 33: "1/3", 50: "1/2", 67: "2/3", 75: "3/4"}[int(math.Round((n-whole)*100))]
	switch {
	case frac == "":
		return strings.TrimRight(fmt.Sprintf("%.2f", n), "0")
	case whole == 0:
		return frac
	}
	return fmt.Sprintf("%.0f %s", whole, frac)
}

func first(xs ...string) string {
	for _, x := range xs {
		if x = strings.TrimSpace(x); x != "" {
			return x
		}
	}
	return ""
}

// isCooked: "4 cups cooked brown rice" is written as food "brown rice" with
// the note "cooked", or as a food called "cooked brown rice".
func isCooked(name, note string) bool {
	n := strings.ToLower(strings.TrimSpace(note))
	return strings.HasPrefix(name, "cooked ") || n == "cooked" ||
		strings.HasPrefix(n, "cooked ") || strings.HasPrefix(n, "cooked,")
}

// uncooked turns a cooked amount into what to buy, for the foods it's known
// for. Rough kitchen numbers, good enough to shop with.
func uncooked(name string, a amount) (amount, bool) {
	if a.kind != volume && a.kind != mass {
		return a, false
	}
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(name, w) {
				return true
			}
		}
		return false
	}
	cups := a.n / mlPerCup
	switch {
	case has("noodle", "pasta", "spaghetti", "penne", "macaroni", "orzo", "linguine", "fettuccine", "rigatoni"):
		if a.kind == volume { // 2 oz dry makes about 1 cup
			return amount{mass, "", cups * 2 * gPerOz}, true
		}
		return amount{mass, "", a.n / 2.2}, true
	case has("rice", "quinoa", "farro", "bulgur", "millet", "barley"):
		return amount{a.kind, "", a.n / 3}, true
	case has("lentil", "couscous"):
		return amount{a.kind, "", a.n / 2.5}, true
	case has("bean", "chickpea") && a.kind == volume && !has("green bean"):
		return amount{count, "can", cups / 1.5}, true // a 15 oz can, drained
	case has("chicken", "turkey", "beef", "pork"):
		if a.kind == volume { // 1 lb raw makes about 3 cups
			return amount{mass, "", cups / 3 * gPerLb}, true
		}
		return amount{mass, "", a.n * 1.35}, true
	}
	return a, false
}
