package planner

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
)

// What the household keeps out (plan/keepout.go), for recipes from Mealie.

// foodRules reads the lists in the settings. What they say of an ingredient is
// remembered from request to request.
func (p *Planner) foodRules(st plan.Settings) *plan.FoodRules {
	key := strings.Join([]string{st.Allergies, st.KeepOut, st.PreferNot}, "\n")
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()
	if p.rules == nil || p.rulesFor != key {
		p.rules, p.rulesFor = st.FoodRules(), key
	}
	return p.rules
}

// openLines puts what is in the recipes that a recipe uses with its own lines. One
// that can't be read is no reason to fail: it's named, so that nobody takes the
// rest for all there is.
func (p *Planner) openLines(ctx context.Context, token string, lines []plan.Line) ([]plan.Line, []string) {
	return plan.Open(lines, func(id string) (string, []plan.Line, bool) {
		r, err := p.recipe(ctx, token, id, "")
		if err != nil {
			p.Log.Warn("reading a recipe that another one uses", "err", err)
			return "", nil, false
		}
		return r.Name, plan.LinesOf(r), true
	})
}

// kept is what the household's rules say of a recipe as it is in Mealie.
func (p *Planner) kept(ctx context.Context, token string, st plan.Settings, r mealie.Recipe) plan.Kept {
	k := p.foodRules(st)
	if len(k.List) == 0 {
		return plan.Kept{}
	}
	lines, unread := p.openLines(ctx, token, plan.LinesOf(r))
	return k.Look(r.Name, lines, unread)
}

// keepOut has the rules look at the whole library. Recipes used in others are in
// it too, so that takes no more reading.
func (p *Planner) keepOut(st plan.Settings, all []plan.Recipe) {
	k := p.foodRules(st)
	if len(k.List) == 0 {
		return
	}
	at := map[string]int{}
	for i, r := range all {
		at[r.ID] = i
	}
	for i, r := range all {
		lines, unread := plan.Open(r.Lines, func(id string) (string, []plan.Line, bool) {
			n, ok := at[id]
			if !ok {
				return "", nil, false
			}
			return all[n].Name, all[n].Lines, true
		})
		all[i].Kept = k.Look(r.Name, lines, unread)
	}
}

// ratherNot says which foods they'd rather avoid are in a recipe.
func ratherNot(x plan.Kept) []string {
	var out []string
	for _, f := range x.Found {
		if f.Strength == plan.RatherNot {
			out = append(out, fmt.Sprintf("You'd rather avoid %s, and this has it: %s.", f.Word, strings.Join(f.Foods, ", ")))
		}
	}
	return out
}

// ---- while cooking

// opens reads the recipes that this one uses. By the recipe's line, so that one
// that is left out tonight doesn't count.
func (p *Planner) opens(ctx context.Context, c *cooking) {
	for i, in := range c.recipe.Ingredients {
		if in.Referenced == nil || in.Referenced.ID == "" {
			continue
		}
		if c.inside == nil {
			c.inside, c.unread = map[int][]plan.Line{}, map[int][]string{}
		}
		lines, unread := p.openLines(ctx, c.token, plan.LinesOf(mealie.Recipe{Ingredients: []mealie.Ingredient{in}}))
		c.inside[i], c.unread[i] = lines, unread
	}
}

// lines are the ingredients of tonight, with what is in the recipes it uses.
func (c *cooking) lines(of []VersionLine) (out []plan.Line, unread []string) {
	for _, l := range of {
		in := c.own(l)
		if in == nil {
			out = append(out, plan.Line{Food: l.Food, Note: l.Note})
			continue
		}
		if in.Referenced != nil && in.Referenced.ID != "" {
			if inside, ok := c.inside[l.From]; ok {
				out, unread = append(out, inside...), append(unread, c.unread[l.From]...)
				continue
			}
			unread = append(unread, l.Food)
		}
		out = append(out, plan.LinesOf(mealie.Recipe{Ingredients: []mealie.Ingredient{*in}})...)
	}
	return out, unread
}

// asked reads the question at i in the conversation; nil = it isn't about what
// somebody can't eat.
func asked(st plan.Settings, chat []CookTurn, i int) *plan.Asked {
	before := ""
	for k := i - 1; k >= 0 && before == ""; k-- {
		if chat[k].You {
			before = chat[k].Text
		}
	}
	var ours []plan.FoodRule
	for _, r := range st.FoodRules().List {
		if r.Strength == plan.Allergy {
			ours = append(ours, r)
		}
	}
	return plan.AskedOf(chat[i].Text, before, ours)
}

// rules are the household's, and what they said in this conversation that
// somebody can't eat. also: a question that isn't in it.
func (c *cooking) rules(st plan.Settings, also string) *plan.FoodRules {
	k := st.FoodRules()
	chat := c.body.Chat
	if also != "" {
		chat = append(slices.Clone(chat), CookTurn{You: true, Text: also})
	}
	for i, x := range chat {
		if !x.You {
			continue
		}
		if a := asked(st, chat, i); a != nil && a.Never {
			k = k.With(a.Foods...)
		}
	}
	return k
}

// allergy answers a question by the names of what is in it. have: the foods
// that have it.
func (c *cooking) allergy(a *plan.Asked) (say string, have []string) {
	if a == nil {
		return "", nil
	}
	return a.Answer(c.lines(c.now().Lines))
}

var (
	sentence = regexp.MustCompile(`[^.!?]+(?:[.!?]+|$)\s*`)
	// Going by names, nobody can say this.
	callsSafe = regexp.MustCompile(`(?i)\b(?:safe(?:ly)?|fine|ok|okay|all right|alright|suitable|no problem|no worries|good to go|go ahead|(?:can|could|may) (?:eat|have|enjoy) (?:this|it|that)|^\s*(?:yes|yep|sure|absolutely|of course))\b`)
	notSafe   = regexp.MustCompile(`(?i)\b(?:not|isn'?t|aren'?t|never|unsafe|can'?t|cannot|shouldn'?t)\b`)
	swapping  = regexp.MustCompile(`(?i)\b(?:swap|use|using|replace|instead|leave|skip|omit|substitut\w*|make it)\b`)
)

// withoutClaims leaves out what a model says about an allergy that nobody can
// know: that it's safe, or that there is none of it in there.
func withoutClaims(text string) string {
	var out strings.Builder
	for _, s := range sentence.FindAllString(text, -1) {
		if callsSafe.MatchString(s) && !notSafe.MatchString(s) || callsFree.MatchString(s) && !swapping.MatchString(s) {
			continue
		}
		out.WriteString(s)
	}
	return strings.TrimSpace(out.String())
}

// speaksOf lists the foods that are kept out and that an answer brings up by
// itself: not those in tonight's recipe.
func (c *cooking) speaksOf(k *plan.FoodRules, text string) []plan.Mention {
	lines, _ := c.lines(c.now().Lines)
	return k.Mentions(text, lines...)
}

// easySwaps are the ready-made changes for what they'd rather avoid.
func (c *cooking) easySwaps(k *plan.FoodRules) []string {
	var out []string
	for _, l := range c.now().Lines {
		if !k.Rathers(l.Food, l.Note) {
			continue
		}
		for _, spec := range readySwaps[readyFor(l.Food)] {
			parts, _, ok := mix(spec, l.Quantity*c.meal.Scale, l.Unit)
			if !ok || slices.ContainsFunc(parts, func(p readyPart) bool { return len(k.Hits(p.food, "")) > 0 }) {
				continue
			}
			out = append(out, parts[0].food+" for the "+l.Food)
			break
		}
	}
	return out
}

// ratherNot is ratherNot with what is easy to swap in tonight's recipe.
func (c *cooking) ratherNot(k *plan.FoodRules, x plan.Kept) []string {
	out := ratherNot(x)
	if swaps := c.easySwaps(k); len(out) > 0 && len(swaps) > 0 {
		out = append(out, "Easy to swap: "+strings.Join(swaps, "; ")+". Ask for it below, and it's worked into the recipe.")
	}
	return out
}
