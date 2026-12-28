// Package grocery turns a week's recipes into a shopping list. Arithmetic
// only: the same plan always gives the same list.
package grocery

import (
	"fmt"
	"html"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
)

// Meal is one planned recipe.
type Meal struct {
	Date   time.Time
	Type   string // lunch, dinner...
	Recipe string // its name
	Scale  float64
	Lines  []mealie.Ingredient
}

// Item is one task on the list. Key stays the same from run to run. Foods are
// keys it may have had before: when each of Mealie's foods was its own item,
// or when fewer wordings were known.
type Item struct {
	Key, Title, HTML string
	Foods            []string

	Food  string // its name alone; "" = nothing to look for in a shop
	Aisle string // by Mealie's label
	Shelf string // where it is in the household's shop; "" = not known
	Found string // what the shop has for it, and about what it costs
	Need  Need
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
	uses             []use
	foods            []string
	late             bool     // some of it is for Wednesday or later
	cooked           bool     // some recipe wants it cooked already
	days             []string // "Sun", "Mon"
	staple           string   // "rice" for brown rice: see plan.StapleOf
}

func (l *line) on(day string) {
	if !slices.Contains(l.days, day) {
		l.days = append(l.days, day)
	}
}

// use is a meal it's for: "Sun dinner, Fish tacos: 1 lb", and what that
// recipe calls the food.
type use struct{ text, food string }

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
// one last item to check rather than one each. Foods in never are left out.
func Build(week time.Time, meals []Meal, never ...string) []Item {
	lines := map[string]*line{}
	for _, m := range meals {
		for _, in := range m.Lines {
			add(lines, week, m, in)
		}
	}
	var buy, check []*line
	leave := neverBuy(never)
	for _, l := range lines {
		if leave.has(l) {
			continue
		}
		if l.athome() {
			check = append(check, l)
		} else {
			buy = append(buy, l)
		}
	}
	order(buy)
	order(check)
	ownKeys(append(slices.Clone(buy), check...))

	tag := "<p>Week of " + week.Format("Jan 2") + "</p>"
	var out []Item
	for _, l := range buy {
		h := list(l.meals())
		if l.late && (l.aisle == "meat" || l.aisle == "seafood") {
			h += "<p>Some of it is for Wednesday or later: freeze that part, and thaw it in the fridge the day before.</p>"
		}
		it := Item{Key: l.key, Title: l.title(), HTML: h + tag, Foods: l.foods, Aisle: l.aisle, Need: l.need()}
		if !l.unparsed {
			it.Food = l.name
		}
		out = append(out, it)
	}
	if len(check) > 0 {
		var names []string
		for _, l := range check {
			names = append(names, l.title())
		}
		out = append(out, Item{Key: "check", Title: fmt.Sprintf("Check at home: %s", plural(float64(len(check)), "thing")), HTML: checklist(names) + tag})
	}
	return out
}

// Buys lists the foods a recipe puts on the grocery list: not what's left out
// of it, nor what is only checked at home.
func Buys(r mealie.Recipe, never ...string) []plan.Buy {
	lines := map[string]*line{}
	for _, in := range r.Ingredients {
		add(lines, time.Time{}, Meal{Scale: 1}, in)
	}
	leave := neverBuy(never)
	var out []plan.Buy
	for _, l := range lines {
		if !leave.has(l) && !l.athome() {
			out = append(out, plan.Buy{Food: l.key, Fresh: l.aisle == "produce"})
		}
	}
	slices.SortFunc(out, func(a, b plan.Buy) int { return strings.Compare(a.Food, b.Food) })
	return out
}

// Staples lists what to cook ahead: the staples used on at least two days,
// even as different foods (chicken breast and thighs), and whatever a recipe
// wants cooked already. Fish is cooked fresh.
func Staples(week time.Time, meals []Meal) []string {
	lines := map[string]*line{}
	for _, m := range meals {
		for _, in := range m.Lines {
			add(lines, week, m, in)
		}
	}
	days := map[string]map[string]bool{}
	for _, l := range lines {
		if days[l.staple] == nil {
			days[l.staple] = map[string]bool{}
		}
		for _, d := range l.days {
			days[l.staple][d] = true
		}
	}
	var pick []*line
	for _, l := range lines {
		if l.cooked && !plan.IsFish(strings.ToLower(l.name)) || l.staple != "" && len(days[l.staple]) >= 2 {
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
	text := m.Date.Format("Mon") + " " + m.Type + ", " + m.Recipe
	// Foods made by the parser may have the line's checkbox in their name.
	if in.Food == nil || strings.TrimSpace(mealie.Unmarked(in.Food.Name)) == "" {
		// Mealie hasn't split this line into amount and food: copy it as it is.
		raw := first(mealie.Unmarked(in.Display), mealie.Unmarked(in.OriginalText), mealie.Unmarked(in.Note))
		if raw == "" {
			return
		}
		if scale != 1 {
			raw += " (×" + number(scale) + ")"
		}
		key := "text:" + strings.ToLower(raw)
		l := lines[key]
		if l == nil {
			l = &line{key: key, name: raw, unparsed: true, staple: plan.StapleOf(strings.ToLower(raw))}
			lines[key] = l
		}
		l.on(m.Date.Format("Mon"))
		l.uses = append(l.uses, use{text: text})
		return
	}
	called := strings.TrimSpace(mealie.Unmarked(in.Food.Name))
	if s, ok := strings.CutSuffix(called, "(s)"); ok {
		called = strings.TrimSpace(s)
	}
	name := strings.ToLower(called)
	if water[name] {
		return
	}
	a := toAmount(in, scale)
	cooked := isCooked(name, in.Note)
	if cooked {
		called = strings.TrimSpace(strings.TrimPrefix(name, "cooked "))
	}
	key0 := formerKey(called, in, a, cooked)
	if m := fruit.FindStringSubmatch(strings.ToLower(called)); m != nil {
		called = m[2] + " " + m[1]
		if a.kind == count && a.unit == "" { // "juice of 2 limes" is 2 limes
			called = m[2]
		}
	}
	unit, bare := unitInName(strings.ToLower(called))
	if unit != "" {
		called = strings.TrimPrefix(bare, "canned ")
		if a.kind == count && a.unit == "" {
			a.unit = unit
		}
	}
	same := canonical(bare)
	split := driedToo[same] && same != "bay leaf" && isFresh(a, in.Note)
	if split {
		same, called = "fresh "+same, "fresh "+strings.ToLower(called)
	}
	if p, ok := pieces[same]; ok {
		same, called = p.food, p.food
		if a.kind == count && a.unit == "" {
			a.unit = p.unit
		}
	}
	written, shown, aisle := a, called, ""
	if in.Food.Label != nil {
		aisle = strings.ToLower(strings.TrimSpace(in.Food.Label.Name))
	}
	if j, ok := juices[same]; ok && len(in.Food.OnHand) == 0 && (a.kind == volume || a.kind == none) {
		same, shown, aisle = j.fruit, j.fruit, "produce"
		if a.kind == volume {
			a = amount{count, "", a.n / j.ml}
		}
	}
	if p, ok := parts[same]; ok && len(in.Food.OnHand) == 0 {
		same, shown, aisle = p.fruit, p.fruit, "produce"
		switch {
		case a.kind != count || a.unit != "":
			a = amount{}
		case p.per > 0:
			a.n /= p.per
		}
	}
	if aisle == "" || aisle == "other" {
		aisle = first(guessAisle(same), aisle)
	}
	key, food := "food:"+same, in.Food.ID
	if split {
		food += ":fresh"
	}
	if cooked {
		if raw, ok := uncooked(name, a); ok {
			a = raw
		} else { // buy it cooked, or work it out yourself
			key, food, shown = key+":cooked", food+":cooked", shown+" (cooked)"
		}
	}
	l := lines[key]
	if l == nil {
		l = &line{key: key, name: shown, staple: plan.StapleOf(name)}
		lines[key] = l
	}
	// What the foods it's made of disagree on can't depend on their order.
	// The shortest name wins, and "jalapeño" over "jalapeno".
	if x, y := len([]rune(shown)), len([]rune(l.name)); x < y || x == y && shown > l.name {
		l.name = shown
	}
	if l.aisle == "" || aisle != "" && aisleRank(aisle) < aisleRank(l.aisle) {
		l.aisle = aisle
	}
	l.onHand = l.onHand || len(in.Food.OnHand) > 0
	if !slices.Contains(l.foods, food) {
		l.foods = append(l.foods, food)
	}
	if key0 != key && !slices.Contains(l.foods, key0) {
		l.foods = append(l.foods, key0)
	}
	l.add(a)
	l.cooked = l.cooked || cooked
	l.on(m.Date.Format("Mon"))
	if s := show(written); s != "" {
		text += ": " + s
	}
	if n := strings.TrimSpace(in.Note); n != "" {
		text += " (" + n + ")"
	}
	l.uses = append(l.uses, use{text, called})
	l.late = l.late || !m.Date.Before(week.AddDate(0, 0, 3))
}

// formerKey is the key the item had before canonical knew as many wordings.
// A list made then may be ticked by now: it's found again by this.
func formerKey(called string, in mealie.Ingredient, a amount, cooked bool) string {
	same := wording(called)
	if p, ok := formerPieces[same]; ok {
		same = p
	}
	if j, ok := juices[same]; ok && len(in.Food.OnHand) == 0 && (a.kind == volume || a.kind == none) {
		same = j.fruit
	}
	if cooked {
		if _, ok := uncooked(strings.ToLower(in.Food.Name), a); !ok {
			same += ":cooked"
		}
	}
	return "food:" + same
}

var formerPieces = map[string]string{"garlic clove": "garlic", "clove garlic": "garlic", "clove of garlic": "garlic",
	"celery stalk": "celery", "celery rib": "celery", "celery stick": "celery"}

// ownKeys: a former key that is another item's key now, or that two items
// share, belongs to one of them only.
func ownKeys(ls []*line) {
	taken := map[string]bool{}
	for _, l := range ls {
		taken[l.key] = true
	}
	for _, l := range ls {
		l.foods = slices.DeleteFunc(l.foods, func(f string) bool {
			if !strings.HasPrefix(f, "food:") {
				return false
			}
			was := taken[f]
			taken[f] = true
			return was
		})
	}
}

// meals says what it's for, and where a recipe words the food differently.
func (l *line) meals() []string {
	var out []string
	for _, u := range l.uses {
		if u.food != "" && !strings.EqualFold(u.food, l.name) {
			u.text += " [" + u.food + "]"
		}
		out = append(out, u.text)
	}
	return out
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
	unit := singular(strings.ToLower(strings.TrimSpace(in.Unit.Name)))
	if justCount[unit] {
		unit = ""
	}
	return amount{count, unit, n}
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
	for _, a := range l.amounts {
		if a.kind == count && a.unit == "" && up(a.n, 1) > 1 {
			name = several(name)
		}
	}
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

// Number writes an amount with the fractions a kitchen uses.
func Number(n float64) string { return number(n) }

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
