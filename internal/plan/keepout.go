package plan

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// What the household keeps out of its food, and how strictly.

// Strength is how much a food is kept out.
type Strength int

const (
	RatherNot Strength = iota + 1 // allowed, but something else comes first
	DontUse                       // never planned or suggested
	Allergy                       // the same, and labels have to be read
)

// FoodRule is one food, or a group of them, that is kept out.
type FoodRule struct {
	Word     string // as somebody wrote it
	Strength Strength
	group    *group // nil = only by the word
	plain    string // the word, for comparing
	not      *group // foods with the word in their name that are something else
}

// readFoodRule reads what somebody wrote for a food: "no gluten", "Tree nuts".
func readFoodRule(word string, s Strength) FoodRule {
	r := FoodRule{Word: word, Strength: s, plain: foodWords(spelled(word))}
	for _, x := range []string{"no ", "any ", "all "} {
		r.plain = strings.TrimPrefix(r.plain, x)
	}
	for _, x := range []string{" free", " allergy", " intolerance"} {
		r.plain = strings.TrimSuffix(r.plain, x)
	}
	r.group, r.not = groupSaid[r.plain], plainOnly[r.plain]
	return r
}

// plainOnly: who writes just "butter" doesn't mean peanut butter.
var plainOnly = map[string]*group{"butter": milkFoods, "cream": milkFoods, "yogurt": milkFoods, "flour": glutenFoods}

// Means says what the word is taken for.
func (r FoodRule) Means() string {
	if r.group != nil {
		return r.group.about
	}
	for _, a := range allergens {
		if a.group != landMeat && a.find(r.plain, false) != "" {
			return fmt.Sprintf("only foods with this word in their name. For %s, write %s", a.about, a.said[0])
		}
	}
	return "only foods with this word in their name"
}

// How is the strength in words.
func (r FoodRule) How() string {
	return map[Strength]string{Allergy: "allergy", DontUse: "don't use", RatherNot: "prefer to avoid"}[r.Strength]
}

// find is the word in a name that says it has this food; "" = none.
func (r FoodRule) find(name string, careful bool) string {
	name = spelled(name)
	if r.group != nil {
		return r.group.find(name, careful)
	}
	if r.plain == "" {
		return ""
	}
	if r.not != nil {
		name = r.not.not.ReplaceAllString(without(name, r.not.free), ",")
	}
	for _, part := range strings.FieldsFunc(name, func(c rune) bool { return strings.ContainsRune(",;()", c) }) {
		text := strings.ReplaceAll(" "+foodWords(part)+" ", " "+r.plain+" free ", " | ")
		if strings.Contains(text, " "+r.plain+" ") {
			return r.Word
		}
	}
	return ""
}

// FoodRules are the household's, the strictest first.
type FoodRules struct {
	List []FoodRule
	mu   sync.Mutex
	seen map[string][]FoodRule // what a line has: the same foods come back in many recipes
}

// FoodRules reads the lists in the settings. A food in two of them counts as
// the stricter.
func (s Settings) FoodRules() *FoodRules {
	k := &FoodRules{seen: map[string][]FoodRule{}}
	for _, x := range []struct {
		list string
		how  Strength
	}{{s.Allergies, Allergy}, {s.KeepOut, DontUse}, {s.PreferNot, RatherNot}} {
		for _, w := range splitFoods(x.list) {
			r := readFoodRule(w, x.how)
			if r.plain != "" && !slices.ContainsFunc(k.List, func(o FoodRule) bool { return o.group != nil && o.group == r.group || o.plain == r.plain }) {
				k.List = append(k.List, r)
			}
		}
	}
	return k
}

func (k *FoodRules) of(s Strength) []FoodRule {
	return slices.DeleteFunc(slices.Clone(k.List), func(r FoodRule) bool { return r.Strength != s })
}

// Allergies are the words on that list.
func (k *FoodRules) Allergies() []string {
	var out []string
	for _, r := range k.of(Allergy) {
		out = append(out, r.Word)
	}
	return out
}

// hits lists the rules that a line falls under.
func (k *FoodRules) hits(l Line) []FoodRule {
	if len(k.List) == 0 {
		return nil
	}
	key := l.Food + "\n" + l.Note
	k.mu.Lock()
	defer k.mu.Unlock()
	if out, ok := k.seen[key]; ok {
		return out
	}
	var out []FoodRule
	for _, r := range k.List {
		if r.find(l.text(r.Strength == Allergy), r.Strength == Allergy) != "" {
			out = append(out, r)
		}
	}
	if len(k.seen) > 5000 {
		clear(k.seen)
	}
	k.seen[key] = out
	return out
}

// Hits lists the rules that a food falls under, the strictest first.
func (k *FoodRules) Hits(food, note string) []FoodRule { return k.hits(Line{Food: food, Note: note}) }

// Blocks is the rule that keeps a food out; nil = none.
func (k *FoodRules) Blocks(food, note string) *FoodRule {
	for _, r := range k.Hits(food, note) {
		if r.Strength >= DontUse {
			return &r
		}
	}
	return nil
}

// BlocksAny: is one of these kept out?
func (k *FoodRules) BlocksAny(foods []string) bool {
	return slices.ContainsFunc(foods, func(f string) bool { return k.Blocks(f, "") != nil })
}

// OnLabel is what to look out for when a food is bought; "" = nothing on the
// allergy list goes by its name.
func (k *FoodRules) OnLabel(food string) string {
	var has []string
	for _, r := range k.Hits(food, "") {
		if r.Strength == Allergy {
			has = append(has, r.Word)
		}
	}
	if len(has) == 0 {
		return ""
	}
	return fmt.Sprintf("Allergy: this has or can have %s. Read the label.", Or(has))
}

// Mention is a food that is kept out, in a sentence.
type Mention struct {
	FoodRule
	Food string
}

// spokenOf: said of a food that isn't to be used.
var spokenOf = regexp.MustCompile(`\b(?:avoid|without|no|not|don'?t|never|instead of|leave out|leaving out|skip|omit|replace|replaces|replacing|swap|rather than)(?: (?:the|any|a|an|use|add|using|adding))* [a-z]+(?: [a-z]+)?`)

// Mentions lists the foods that are kept out and that a text brings up. in: the
// recipe it is about; what is in there may be named.
func (k *FoodRules) Mentions(text string, in ...Line) []Mention {
	var out []Mention
	for _, r := range k.List {
		if r.Strength < DontUse {
			continue
		}
		rest := spokenOf.ReplaceAllString(spelled(text), ",")
		for range 20 {
			w := r.find(rest, false)
			if w == "" {
				break
			}
			of := FoodRule{Word: w, plain: foodWords(w)}
			if !slices.ContainsFunc(r.names(), func(s string) bool { return foodWords(s) == of.plain }) && !slices.ContainsFunc(in, func(l Line) bool { return of.find(l.Food, false) != "" || of.plain == "" }) {
				out = append(out, Mention{r, w})
				break
			}
			if r.group == nil {
				break
			}
			rest = strings.ReplaceAll(rest, w, ",")
		}
	}
	return out
}

// names are the words for a group itself: "that has milk in it" suggests none.
func (r FoodRule) names() []string {
	if r.group == nil {
		return nil
	}
	return r.group.said
}

// Rathers: is this something they'd rather avoid?
func (k *FoodRules) Rathers(food, note string) bool {
	return slices.ContainsFunc(k.Hits(food, note), func(r FoodRule) bool { return r.Strength == RatherNot })
}

// Refused says to a model why it can't bring in a food; "" = it can.
func (k *FoodRules) Refused(food, note string) string {
	r := k.Blocks(food, note)
	switch {
	case r == nil:
		return ""
	case r.Strength == Allergy:
		return fmt.Sprintf("%s has or can have %s, and that is an allergy", food, r.Word)
	}
	return fmt.Sprintf("%s has %s, which the household keeps out", food, r.Word)
}

// Found is a rule that a recipe falls under, and by which of its foods.
type Found struct {
	FoodRule
	Foods []string
	Maybe []string // these often have it, though their name doesn't say so
}

// Kept is what the household's rules say of a recipe.
type Kept struct {
	Found     []Found
	Unread    []string // with an allergy: recipes in it that can't be looked into
	Blind     bool     // with an allergy: it has no ingredients written down
	allergies []string
}

// Look goes over a recipe. unread: recipes in it whose ingredients aren't there.
func (k *FoodRules) Look(name string, lines []Line, unread []string) Kept {
	var out Kept
	if len(k.List) == 0 {
		return out
	}
	if out.allergies = k.Allergies(); len(out.allergies) > 0 {
		out.Unread, out.Blind = unread, len(lines) == 0
	}
	for _, r := range k.List {
		f := Found{FoodRule: r}
		for _, l := range lines {
			if !slices.ContainsFunc(k.hits(l), func(h FoodRule) bool { return h.Word == r.Word }) {
				continue
			}
			to := &f.Foods
			if r.Strength == Allergy && r.find(l.text(true), false) == "" {
				to = &f.Maybe
			}
			if r.find(l.Food, r.Strength == Allergy) == "" { // it's the note that says so
				l.Food += ", " + strings.TrimSpace(l.Note)
			}
			if s := l.said(); !slices.Contains(*to, s) {
				*to = append(*to, s)
			}
		}
		// "Garlic butter chicken" may not say so in its ingredients.
		if r.Strength == Allergy && len(f.Foods) == 0 && r.find(name, false) != "" {
			f.Foods = []string{"\"" + name + "\""}
		}
		if len(f.Foods)+len(f.Maybe) > 0 {
			out.Found = append(out.Found, f)
		}
	}
	return out
}

// few names some of a list.
func few(xs []string) string {
	if len(xs) > 4 {
		return strings.Join(xs[:4], ", ") + " and more"
	}
	return strings.Join(xs, ", ")
}

// Or joins words as in a sentence.
func Or(xs []string) string {
	if n := len(xs); n > 1 {
		return strings.Join(xs[:n-1], ", ") + " or " + xs[n-1]
	}
	return strings.Join(xs, "")
}

// Out is why the planner doesn't plan a recipe by itself; "" = it may.
func (x Kept) Out() string {
	for _, f := range x.Found {
		switch {
		case f.Strength == Allergy && len(f.Foods) > 0:
			return fmt.Sprintf("it has %s, and %s is on your allergy list", few(f.Foods), f.Word)
		case f.Strength == Allergy:
			return fmt.Sprintf("it has %s, which often has %s, and that is on your allergy list", few(f.Maybe), f.Word)
		case f.Strength == DontUse:
			return fmt.Sprintf("it has %s, and you don't use %s", few(f.Foods), f.Word)
		}
	}
	switch {
	case len(x.Unread) > 0:
		return fmt.Sprintf("what is in the %s can't be checked for %s", few(x.Unread), Or(x.allergies))
	case x.Blind:
		return "it has no ingredients to check for " + Or(x.allergies)
	}
	return ""
}

// Rather lists what a recipe has that they'd rather avoid.
func (x Kept) Rather() []string {
	var out []string
	for _, f := range x.Found {
		if f.Strength == RatherNot {
			out = append(out, f.Word)
		}
	}
	return out
}

// Warnings say what is wrong with cooking a recipe all the same.
func (x Kept) Warnings() []string {
	var out []string
	for _, f := range x.Found {
		switch f.Strength {
		case Allergy:
			if len(f.Foods) > 0 {
				out = append(out, fmt.Sprintf("On your allergy list: %s. This has it, by name: %s.", f.Word, few(f.Foods)))
			}
			if len(f.Maybe) > 0 {
				out = append(out, fmt.Sprintf("On your allergy list: %s. This often has it: %s.", f.Word, few(f.Maybe)))
			}
		case DontUse:
			out = append(out, fmt.Sprintf("You don't use %s, and this has it: %s.", f.Word, few(f.Foods)))
		}
	}
	if len(x.Unread) > 0 {
		out = append(out, fmt.Sprintf("What is in the %s can't be checked for %s.", few(x.Unread), Or(x.allergies)))
	}
	if x.Blind {
		out = append(out, fmt.Sprintf("There are no ingredients to check for %s.", Or(x.allergies)))
	}
	return out
}

// Labels is what always goes with an allergy: going by names proves nothing.
func (x Kept) Labels() string {
	if len(x.allergies) == 0 {
		return ""
	}
	s := fmt.Sprintf("Allergies: read every label for %s. The planner only goes by the names of ingredients.", Or(x.allergies))
	if len(x.Warnings()) == 0 {
		s = fmt.Sprintf("No ingredient here says %s in its name, but that doesn't make it safe. ", Or(x.allergies)) + s
	}
	return s
}

// ForModel tells a model what is kept out; "" = nothing.
func (k *FoodRules) ForModel() string {
	var out []string
	for _, x := range []struct {
		how  Strength
		text string
	}{{Allergy, "Allergies in the household: %s. Never use or suggest those, or anything made with them, and never call anything safe for them."},
		{DontUse, "The household keeps out: %s. Never use or suggest those."},
		{RatherNot, "They would rather avoid: %s. That is allowed, but choose or suggest something without it where that is about as good."}} {
		var ws []string
		for _, r := range k.of(x.how) {
			w := r.Word
			if r.group != nil {
				w += " (" + r.group.about + ")"
			}
			ws = append(ws, w)
		}
		if len(ws) > 0 {
			out = append(out, fmt.Sprintf(x.text, strings.Join(ws, "; ")))
		}
	}
	return strings.Join(out, "\n")
}

// splitFoods reads a list of foods. A missing comma may not make "nuts and
// milk" a food of that name, which nothing has.
func splitFoods(s string) []string {
	var out []string
	for _, w := range foodListEnds.Split(strings.ToLower(s), -1) {
		if w = strings.Join(strings.Fields(w), " "); w != "" && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

var foodListEnds = regexp.MustCompile(`[,;\n]|\s(?:and|or|&)\s`)

// ---- how it's stored

// stored is the settings as they're kept. keep_out has the allergies too: a
// version of the planner from before there was a list of those then still
// keeps them out.
type stored Settings

func (s Settings) MarshalJSON() ([]byte, error) {
	have := splitFoods(s.KeepOut)
	for _, a := range splitFoods(s.Allergies) {
		if !slices.Contains(have, a) {
			have = append(have, a)
			s.KeepOut = strings.TrimPrefix(strings.TrimSpace(s.KeepOut)+", "+a, ", ")
		}
	}
	return json.Marshal(stored(s))
}

func (s *Settings) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, (*stored)(s)); err != nil {
		return err
	}
	if a := splitFoods(s.Allergies); len(a) > 0 {
		var keep []string
		for _, w := range strings.Split(s.KeepOut, ",") {
			if w = strings.TrimSpace(w); w != "" && !slices.Contains(a, strings.ToLower(w)) {
				keep = append(keep, w)
			}
		}
		s.KeepOut = strings.Join(keep, ", ")
	}
	return nil
}
