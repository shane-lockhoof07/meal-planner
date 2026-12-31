package plan

import (
	"fmt"
	"hash/fnv"
	"math/rand"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Slot is a meal to cook. Lunches from Monday to Friday are the dinner of the
// day before, so they aren't slots.
type Slot struct {
	Key       string // "tue-dinner"
	Day       int    // 0 = Sunday
	Meal      string // "lunch" or "dinner"
	Leftovers bool   // cook double: tomorrow's lunch
	Batch     string // "A": staples cooked on Sunday, "B": on Wednesday, "": cooked fresh
	Reheat    bool   // the staples are ready, so it should be quick
}

// Slots is the week. A staple is eaten at most three days after it was
// cooked: Sunday's last shows up in Wednesday's lunch, Wednesday's in
// Friday's dinner.
var Slots = []Slot{
	{Key: "sun-lunch", Day: 0, Meal: "lunch"},
	{Key: "sun-dinner", Day: 0, Meal: "dinner", Leftovers: true, Batch: "A"},
	{Key: "mon-dinner", Day: 1, Meal: "dinner", Leftovers: true, Batch: "A", Reheat: true},
	{Key: "tue-dinner", Day: 2, Meal: "dinner", Leftovers: true, Batch: "A", Reheat: true},
	{Key: "wed-dinner", Day: 3, Meal: "dinner", Leftovers: true, Batch: "B"},
	{Key: "thu-dinner", Day: 4, Meal: "dinner", Leftovers: true, Batch: "B", Reheat: true},
	{Key: "fri-dinner", Day: 5, Meal: "dinner", Batch: "B", Reheat: true},
	{Key: "sat-lunch", Day: 6, Meal: "lunch"},
	{Key: "sat-dinner", Day: 6, Meal: "dinner"},
}

var DayNames = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}

func SlotIndex(key string) int {
	for i, s := range Slots {
		if s.Key == key {
			return i
		}
	}
	return -1
}

func (s Slot) Name() string { return DayNames[s.Day] + " " + s.Meal }

// Settings are the household's wishes. All of them are soft, except for the
// foods that are kept out.
type Settings struct {
	Servings       int    `json:"servings"`        // per meal, for everyone together
	WeeknightMin   int    `json:"weeknight_min"`   // minutes, on a weeknight that also cooks staples
	ReheatMin      int    `json:"reheat_min"`      // minutes, when the staples are ready
	Targets        string `json:"targets"`         // "fish>=2 dinners, red_meat<=1"
	Prefer         string `json:"prefer"`          // features, comma separated
	Avoid          string `json:"avoid"`           // features, comma separated
	Note           string `json:"note"`            // anything else the model should know
	MaxSuggestions int    `json:"max_suggestions"` // new recipes a week; 0 = none
	Feeds          string `json:"feeds"`           // recipe sites' RSS feeds, one per line
	NeverBuy       string `json:"never_buy"`       // foods the grocery list leaves out, comma separated
	FewerItems     int    `json:"fewer_items"`     // how much a short grocery list counts: 0 = not, 3 = a lot
	Versions       bool   `json:"versions"`        // have the model write simpler and premade versions after a draft
	// Foods, or groups of them, comma separated: see keepout.go.
	Allergies string `json:"allergies"`  // never, and labels have to be read
	KeepOut   string `json:"keep_out"`   // not used: never planned, suggested or brought in
	PreferNot string `json:"prefer_not"` // allowed, but something else comes first
	LunchAt   string `json:"lunch_at"`   // when they eat: what to start ahead counts back from it
	DinnerAt  string `json:"dinner_at"`
	ShopBy    string `json:"shop_by"` // on Saturday: nothing should have to be started earlier
}

func Defaults() Settings {
	return Settings{Servings: 3, WeeknightMin: 45, ReheatMin: 30, NeverBuy: "salt, black pepper", FewerItems: 2, Versions: true,
		LunchAt: "12:00", DinnerAt: "18:00", ShopBy: "12:00"}
}

// Never lists the foods that are never put on the grocery list.
func (s Settings) Never() []string { return split(s.NeverBuy) }

// Check reports the first thing wrong with the settings.
func (s Settings) Check() error {
	if s.Servings < 1 || s.Servings > 20 {
		return fmt.Errorf("servings must be 1 to 20")
	}
	if s.WeeknightMin < 0 || s.ReheatMin < 0 || s.WeeknightMin > 600 || s.ReheatMin > 600 {
		return fmt.Errorf("minutes must be 0 to 600")
	}
	if s.MaxSuggestions < 0 || s.MaxSuggestions > 5 {
		return fmt.Errorf("new recipes a week must be 0 to 5")
	}
	if s.FewerItems < 0 || s.FewerItems > 3 {
		return fmt.Errorf("fewer things to buy must be 0 to 3")
	}
	if _, err := ParseTargets(s.Targets); err != nil {
		return err
	}
	for _, t := range []string{s.LunchAt, s.DinnerAt, s.ShopBy} {
		if _, err := Clock(t); err != nil {
			return err
		}
	}
	for _, l := range []string{s.Prefer, s.Avoid} {
		for _, f := range split(l) {
			if !KnownFeature(f) {
				return fmt.Errorf("%q isn't one of: %s", f, strings.Join(Features, ", "))
			}
		}
	}
	for _, f := range s.FeedList() {
		if !strings.HasPrefix(f, "https://") {
			return fmt.Errorf("a feed must start with https://: %q", f)
		}
	}
	return nil
}

func (s Settings) FeedList() []string { return strings.Fields(s.Feeds) }

func split(s string) []string {
	var out []string
	for _, x := range strings.Split(s, ",") {
		if x = strings.ToLower(strings.TrimSpace(x)); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// Target is a number of meals a week with a feature.
type Target struct {
	Feature     string
	Min, Max    int // Max -1 = no limit
	DinnersOnly bool
}

var targetRE = regexp.MustCompile(`^([a-z_]+)\s*(>=|<=)\s*(\d)(\s+dinners?)?$`)

// ParseTargets reads "fish>=2 dinners, legumes>=3, red_meat<=1".
func ParseTargets(s string) ([]Target, error) {
	var out []Target
	for _, part := range split(s) {
		m := targetRE.FindStringSubmatch(part)
		if m == nil || !KnownFeature(m[1]) {
			return nil, fmt.Errorf("%q must look like fish>=2 dinners or red_meat<=1, with one of: %s", part, strings.Join(Features, ", "))
		}
		n, _ := strconv.Atoi(m[3])
		t := Target{Feature: m[1], Max: -1, DinnersOnly: m[4] != ""}
		if m[2] == ">=" {
			t.Min = n
		} else {
			t.Max = n
		}
		out = append(out, t)
	}
	return out, nil
}

// Problem is one week to fill.
type Problem struct {
	Recipes  []Recipe
	Settings Settings
	// Fixed slots are taken: by a recipe someone planned already (it counts
	// towards the targets), or by nothing (eating out).
	Fixed map[int]*Recipe
	// Locked slots have a requested recipe.
	Locked map[int]int
	// Picks are the model's choices: kept, unless the rules say otherwise.
	Picks map[int]int
	// Seed varies ties from week to week; the same seed gives the same plan.
	Seed string
}

// Plan maps a slot to an index in Problem.Recipes; -1 is nothing.
type Plan []int

// never is more than anything else can cost.
const never = 1e6

type solver struct {
	Problem
	targets       []Target
	prefer, avoid []string
	solo          [][]float64 // what a recipe costs in a slot by itself
	may           []int       // the recipes without anything that is kept out
	open          []int       // slots to fill
	pickCost      []float64   // what it costs not to follow the model there
	basket        basket
}

// Solve fills the open slots as well as the recipes allow.
func Solve(p Problem) Plan {
	s := newSolver(p)
	rng := rand.New(rand.NewSource(int64(hash(p.Seed))))
	var best Plan
	bestCost := 0.0
	for try := 0; try < 12; try++ {
		a := s.start(try, rng)
		c := s.climb(a)
		if best == nil || c < bestCost-1e-9 {
			best, bestCost = append(Plan{}, a...), c
		}
	}
	return best
}

func newSolver(p Problem) *solver {
	s := &solver{Problem: p, prefer: split(p.Settings.Prefer), avoid: split(p.Settings.Avoid)}
	s.targets, _ = ParseTargets(p.Settings.Targets)
	for i := range Slots {
		_, fixed := p.Fixed[i]
		_, locked := p.Locked[i]
		if !fixed && !locked {
			s.open = append(s.open, i)
		}
		row := make([]float64, len(p.Recipes))
		for j, r := range p.Recipes {
			row[j] = s.alone(Slots[i], r)
		}
		s.solo = append(s.solo, row)
		s.pickCost = append(s.pickCost, 8)
	}
	s.Picks = map[int]int{}
	for i, r := range p.Picks {
		if p.Recipes[r].Kept.Out() == "" {
			s.Picks[i] = r
		}
	}
	for r := range p.Recipes {
		if p.Recipes[r].Kept.Out() == "" {
			s.may = append(s.may, r)
		}
	}
	s.basket = newBasket(p)
	s.doubtPicks()
	return s
}

// alone is the part of the cost that doesn't depend on the rest of the week.
func (s *solver) alone(sl Slot, r Recipe) float64 {
	c := float64(hash(s.Seed+r.ID+sl.Key)%1000) / 1000 // ties
	if r.DaysAgo > 0 && r.DaysAgo <= 28 {
		c += 11 * (1 - float64(r.DaysAgo)/35) // less than a missed target
	}
	limit := 0
	if sl.Day >= 1 && sl.Day <= 5 {
		limit = s.Settings.WeeknightMin
		if sl.Reheat {
			limit = s.Settings.ReheatMin
		}
	}
	if limit > 0 && r.Minutes > limit {
		c += min(float64(r.Minutes-limit)/5, 12)
	}
	for _, f := range s.prefer {
		if r.Features[f] {
			c -= 2
		}
	}
	for _, f := range s.avoid {
		if r.Features[f] {
			c += 6
		}
	}
	c += 6 * float64(len(r.Kept.Rather()))
	if r.Kept.Out() != "" {
		c += never // for people who choose themselves: last, and with the reason
	}
	lunch, dinner := r.has("lunch"), r.has("dinner")
	if sl.Meal == "lunch" && lunch {
		c -= 3
	}
	if lunch != dinner && lunch != (sl.Meal == "lunch") {
		c += 6
	}
	if r.Suggested {
		c -= 4 // give it a chance
	}
	if r.BeforeShopping(s.Settings, sl) {
		c += tooEarly
	}
	if r.Taste.Liked {
		c -= 2 // as much as something to prefer: it doesn't come back sooner
	}
	if r.Taste.Disliked {
		c += unwanted
	}
	return c
}

func (s *solver) at(a Plan, i int) *Recipe {
	if f, ok := s.Fixed[i]; ok {
		return f
	}
	if a[i] < 0 {
		return nil
	}
	return &s.Recipes[a[i]]
}

func (s *solver) cost(a Plan) float64 {
	c := 0.0
	uses, protein := map[string]int{}, map[string]int{}
	suggested := 0
	for i := range Slots {
		if _, fixed := s.Fixed[i]; !fixed {
			if a[i] < 0 {
				c += 40 + mostNew*s.basket.each // never cheaper than cooking something
			} else {
				c += s.solo[i][a[i]]
			}
			if want, ok := s.Picks[i]; ok && want != a[i] {
				c += s.pickCost[i]
			}
		}
		r := s.at(a, i)
		if r == nil {
			continue
		}
		uses[r.Dish()]++
		if r.Protein != "" {
			protein[r.Protein]++
		}
		if r.Suggested {
			suggested++
		}
	}
	for _, b := range batches {
		c += s.batchCost(a, b)
	}
	c += s.basketCost(a)
	for _, n := range uses {
		c += 30 * float64((n-1)*(n-1))
	}
	for _, n := range protein {
		if n > 4 {
			c += 5 * float64(n-4)
		}
	}
	if over := suggested - s.Settings.MaxSuggestions; over > 0 {
		c += 25 * float64(over)
	}
	for _, t := range s.targets {
		n := s.count(a, t)
		if n < t.Min {
			c += 12 * float64(t.Min-n)
		}
		if t.Max >= 0 && n > t.Max {
			c += 14 * float64(n-t.Max)
		}
	}
	return c
}

func (s *solver) count(a Plan, t Target) int {
	n := 0
	for i, sl := range Slots {
		if t.DinnersOnly && sl.Meal != "dinner" {
			continue
		}
		if r := s.at(a, i); r != nil && r.Features[t.Feature] {
			n++
		}
	}
	return n
}

func (s *solver) start(try int, rng *rand.Rand) Plan {
	a := make(Plan, len(Slots))
	for i := range a {
		a[i] = -1
		if r, ok := s.Locked[i]; ok {
			a[i] = r
		}
	}
	for _, i := range s.open {
		if r, ok := s.Picks[i]; ok && try == 0 {
			a[i] = r
		} else if try > 1 && len(s.may) > 0 {
			a[i] = s.may[rng.Intn(len(s.may))]
		}
	}
	return a
}

// climb changes one slot, or swaps two, as long as that helps.
func (s *solver) climb(a Plan) float64 {
	cur := s.cost(a)
	for round := 0; round < 200; round++ {
		best, apply := cur-1e-6, func() {}
		found := false
		for _, i := range s.open {
			was := a[i]
			try := func(r int) {
				if r == was {
					return
				}
				a[i] = r
				if c := s.cost(a); c < best {
					best, found, apply = c, true, func() { a[i] = r }
				}
			}
			try(-1)
			for _, r := range s.may {
				try(r)
			}
			a[i] = was
		}
		for x, i := range s.open {
			for _, j := range s.open[x+1:] {
				if a[i] == a[j] {
					continue
				}
				a[i], a[j] = a[j], a[i]
				if c := s.cost(a); c < best {
					i, j := i, j
					best, found, apply = c, true, func() { a[i], a[j] = a[j], a[i] }
				}
				a[i], a[j] = a[j], a[i]
			}
		}
		if !found {
			return cur
		}
		apply()
		cur = best
	}
	return cur
}

// Alternatives ranks the recipes for one slot, the rest of the week staying
// as it is. The best come first.
func Alternatives(p Problem, week Plan, slot int) []int {
	fixed := map[int]*Recipe{}
	for k, v := range p.Fixed {
		if k != slot {
			fixed[k] = v
		}
	}
	p.Fixed, p.Locked, p.Picks = fixed, nil, nil
	s := newSolver(p)
	a := append(Plan{}, week...)
	type scored struct {
		r int
		c float64
	}
	var all []scored
	for r := range p.Recipes {
		a[slot] = r
		all = append(all, scored{r, s.cost(a)})
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].c < all[j].c })
	out := make([]int, len(all))
	for i, x := range all {
		out[i] = x.r
	}
	return out
}

// Shortlist is what the model gets to choose from: the best on their own,
// with room kept for whatever the targets ask for.
func Shortlist(p Problem, max int, always map[int]bool) []int {
	s := newSolver(p)
	var idx []int
	score := make([]float64, len(p.Recipes))
	for r := range p.Recipes {
		if p.Recipes[r].Kept.Out() != "" || p.Recipes[r].Taste.Disliked && !always[r] {
			continue
		}
		idx = append(idx, r)
		for i := range Slots {
			score[r] += s.solo[i][r] / float64(len(Slots))
		}
		if always[r] {
			score[r] -= 1000
		}
		for _, t := range s.targets {
			if t.Min > 0 && p.Recipes[r].Features[t.Feature] {
				score[r] -= 6
			}
		}
	}
	sort.SliceStable(idx, func(a, b int) bool { return score[idx[a]] < score[idx[b]] })
	if len(idx) > max {
		idx = idx[:max]
	}
	sort.Ints(idx)
	return idx
}

// Progress is how the week does on one target.
type Progress struct {
	Label string
	Have  int
	OK    bool
}

// Check counts the targets over a week of recipes (nil = nothing planned).
func Check(st Settings, week []*Recipe) []Progress {
	targets, _ := ParseTargets(st.Targets)
	var out []Progress
	for _, t := range targets {
		n := 0
		for i, r := range week {
			if r != nil && r.Features[t.Feature] && (!t.DinnersOnly || Slots[i].Meal == "dinner") {
				n++
			}
		}
		what := strings.ReplaceAll(t.Feature, "_", " ")
		if t.DinnersOnly {
			what += " dinners"
		}
		if t.Max >= 0 {
			out = append(out, Progress{fmt.Sprintf("%s: at most %d", what, t.Max), n, n <= t.Max})
		} else {
			out = append(out, Progress{fmt.Sprintf("%s: at least %d", what, t.Min), n, n >= t.Min})
		}
	}
	return out
}

// Scale is how much of the recipe to make for a slot.
func Scale(sl Slot, perMeal int, recipeServings float64) float64 {
	// To the nearest quarter, never less than needed by more than a bite.
	n := float64(int(quarters(sl, perMeal, recipeServings) + 0.9))
	if n < 1 {
		n = 1
	}
	return n / 4
}

func hash(s string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(s))
	return h.Sum32()
}
