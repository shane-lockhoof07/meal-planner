package plan

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Questions about what somebody can't eat: "is this ok for a dairy allergy?",
// "my son can't have eggs", "is there milk in this?".

var (
	// An allergy, or a food somebody never eats: it counts for what is suggested
	// too. "I don't have milk" isn't one.
	asksNever  = regexp.MustCompile(`\b(?:allerg\w*|anaphyla\w*|intoleran\w*|celiac|coeliac|vegan|vegetarian|sensitive to|(?:can'?t|cannot|can not|won'?t|doesn'?t|don'?t|does not|do not|mustn'?t|must not|shouldn'?t|should not|(?:not|isn'?t|aren'?t) allowed(?: to)?|not supposed to|unable to) (?:ever )?(?:eat|tolerate|digest|stomach)|(?:can'?t|cannot|can not|mustn'?t|must not|shouldn'?t|should not|(?:not|isn'?t|aren'?t) allowed(?: to)?|not supposed to|unable to) (?:ever )?(?:have|do))\b`)
	saysOfFree = regexp.MustCompile(`\b([a-z]+)[- ]free\b`)
	// The food that such a question names comes after, or before, these.
	namesAfter  = regexp.MustCompile(`\b(?:allergic(?: reaction)? to|allerg(?:y|ies) to|intoleran(?:t|ce) (?:to|of)|sensitive to|(?:can'?t|cannot|can not|won'?t|doesn'?t|don'?t|does not|do not|mustn'?t|must not|shouldn'?t|should not|allowed(?: to)?|supposed to|unable to) (?:ever )?(?:eat|tolerate|digest|stomach|have|do)) ([^.?!;:]+)`)
	namesBefore = regexp.MustCompile(`\b([a-z]{3,}(?: (?:nut|seed|bean|sauce))?)[- ](?:allergy|allergies|intoleran(?:t|ce)|allergic)\b`)
	// Only asks what is in it.
	asksWhether = regexp.MustCompile(`\b(?:(?:is|are|was|isn'?t|aren'?t) there (?:any )?([^.?!;:]+?) in (?:this|that|it|here|the|there)\b|any ([^.?!;:]+?) in (?:this|that|it|here|the)\b|(?:does|do|did|will|would|doesn'?t) (?:this|that|it|these|the [a-z]+(?: [a-z]+)?) (?:have|contain|include) (?:any )?([^.?!;:]+)|\bcontain(?:s|ing)? (?:any )?([^.?!;:]+))`)
	goesOn      = regexp.MustCompile(`^(?:and |or |ok |so )*(?:(?:what|how) about |for )?(?:an? |the )?([^.?!;:]+)`)

	partsOf = regexp.MustCompile(`,|\s(?:and|or|nor)\s|&|/`)
	// Where the name of a food ends and the sentence goes on.
	foodEnds = regexp.MustCompile(`\s(?:is|are|was|can|could|so|but|because|what|which|will|would|should|does|do|in|for|at|if|when|any ?more|though|right|he|she|they|we|i|it|this|that|though|either|too|here|instead|please|ok|okay|to)\b.*$`)
	leading  = regexp.MustCompile(`^(?:(?:the|a|an|any|some|all|much|too|her|his|my|our|their|of|with|has|have|severe|bad|mild|other|raw|cooked)\s+)+`)
	noFood   = set(`this that it them these those everything anything something nothing one ones two substitute substitutes alternative alternatives way enough time room difference
		point step steps food foods what many more less else is are can to be done known family member kid kids child son daughter friend guest guests husband wife a an the no and or if so but
		our my her his their your with has have much people person someone somebody anybody anyone allergen allergens allergy allergies trouble problem reason chance leftovers dinner lunch tonight`)
)

func set(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

// Asked is what a question says somebody can't eat, or wants to know of.
type Asked struct {
	Foods []FoodRule
	Never bool // somebody can't eat it, and not only: is it in there?
}

// AskedOf reads a question; before is the one that came before it. It returns
// nil when it isn't about that. without: what to go by when an allergy isn't
// named, as in "is this ok with our allergies?".
func AskedOf(q, before string, without []FoodRule) *Asked {
	q = spelled(q)
	out := &Asked{Never: asksNever.MatchString(q)}
	add := func(r FoodRule) {
		if r.plain != "" && !slices.ContainsFunc(out.Foods, func(o FoodRule) bool { return o.plain == r.plain || r.group != nil && o.group == r.group }) {
			r.Strength = Allergy
			out.Foods = append(out.Foods, r)
		}
	}
	known := func(text string) bool {
		found := false
		for _, a := range allergens {
			if a.asked.MatchString(text) {
				add(FoodRule{Word: a.name, group: a.group, plain: a.name})
				found = true
			}
		}
		return found
	}
	named := func(text string) {
		for _, x := range partsOf.Split(text, -1) {
			x = foodEnds.ReplaceAllString(" "+strings.TrimSpace(x)+" ", "")
			if x = strings.TrimSpace(leading.ReplaceAllString(strings.TrimSpace(x), "")); known(x) {
				continue
			}
			ws := strings.Fields(x)
			if len(ws) == 0 || len(ws) > 3 || slices.ContainsFunc(ws, func(w string) bool { return noFood[w] }) {
				continue
			}
			add(readFoodRule(x, Allergy))
		}
	}
	for _, m := range saysOfFree.FindAllStringSubmatch(q, -1) {
		if known(m[1]) {
			out.Never = true
		}
	}
	if out.Never {
		known(q)
		for _, re := range []*regexp.Regexp{namesAfter, namesBefore} {
			for _, m := range re.FindAllStringSubmatch(q, -1) {
				named(m[1])
			}
		}
		if len(out.Foods) == 0 {
			for _, r := range without {
				add(r)
			}
		}
		return out
	}
	for _, m := range asksWhether.FindAllStringSubmatch(q, -1) {
		if x := firstOf(m[1:]...); !strings.HasPrefix(x, "to ") && !strings.HasPrefix(x, "been ") {
			named(x)
		}
	}
	// "And eggs?"
	if len(out.Foods) == 0 && before != "" && len(strings.Fields(q)) <= 6 && regexpFollow.MatchString(q) {
		if x := AskedOf(before, "", nil); x != nil {
			if m := goesOn.FindStringSubmatch(q); m != nil {
				out.Never = x.Never
				named(m[1])
			}
		}
	}
	if len(out.Foods) == 0 {
		return nil
	}
	return out
}

var regexpFollow = regexp.MustCompile(`^(?:and|or|what about|how about)\b`)

// With adds what somebody said they can't eat to the household's rules.
func (k *FoodRules) With(more ...FoodRule) *FoodRules {
	out := &FoodRules{seen: map[string][]FoodRule{}}
	for _, r := range slices.Concat(more, k.List) {
		if !slices.ContainsFunc(out.List, func(o FoodRule) bool { return o.plain == r.plain && o.Strength >= r.Strength }) {
			out.List = append(out.List, r)
		}
	}
	return out
}

// Answer says what of a recipe has the foods that were asked about, by the
// names. It never says that something is safe. have: those that have it.
func (a *Asked) Answer(lines []Line, unread []string) (say string, have []string) {
	var said, none []string
	cant := false
	for _, r := range a.Foods {
		var is, may []string
		for _, l := range lines {
			switch text := l.text(true); {
			case r.find(text, false) != "":
				is = append(is, l.said())
			case r.find(text, true) != "":
				may = append(may, l.said())
			}
		}
		is, may = slices.Compact(is), slices.Compact(may)
		switch {
		case len(is) > 0:
			said = append(said, fmt.Sprintf("%s usually has %s.", upper(strings.Join(is, ", ")), r.Word))
		case len(may) == 0 && r.group == nil:
			cant = true
			said = append(said, fmt.Sprintf("I can't check %s: read the labels.", r.Word))
		case len(may) == 0:
			none = append(none, r.Word)
		}
		if len(may) > 0 {
			said = append(said, fmt.Sprintf("%s often has %s.", upper(strings.Join(may, ", ")), r.Word))
		}
		have = append(append(have, is...), may...)
	}
	if len(a.Foods) == 0 {
		return "I can't check that one: read the labels.", nil
	}
	if len(lines) == 0 {
		return "There are no ingredients here to go by: read the labels.", nil
	}
	switch hidden := few(unread); {
	case len(unread) > 0 && len(have) == 0 && len(none) > 0:
		said = append(said, fmt.Sprintf("I can't see what is in the %s. Nothing else here has %s by its name.", hidden, Or(none)))
	case len(unread) > 0:
		said = append(said, fmt.Sprintf("I can't see what is in the %s.", hidden))
	case len(have) == 0 && len(none) > 0: // what isn't in it doesn't matter otherwise
		said = append(said, fmt.Sprintf("Nothing here has %s by its name.", Or(none)))
	}
	if !cant || len(said) > 1 {
		said = append(said, "Other things can have it too, so read the labels.")
	}
	return strings.Join(said, " "), have
}

func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
