package planner

import (
	"fmt"
	"html"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"meal-planner/internal/grocery"
	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
)

// Reading a recipe for the cook: the amounts for tonight, what a step uses,
// and the times in it that want a timer.

// Timer is a time a step mentions. For "10 to 12 minutes" it's the 10: better
// to look too early.
type Timer struct {
	Label   string
	Seconds int
}

// longestTimer: beyond it, it's soaking or chilling, and the reminders for
// what to start ahead are for that.
const longestTimer = 6 * 3600

const amountWords = `\d+ \d/\d|\d+/\d+|\d+(?:\.\d+)?|\d*[½¼¾⅓⅔]|half an|an?|one|two`

var timeIn = regexp.MustCompile(`(?i)(?:^|[^\w./])(` + amountWords + `)(?:\s*(?:-|–|—|to|or)\s*(` + amountWords + `))?[\s-]*(hours?|hrs?|minutes?|mins?|seconds?|secs?)\b`)

// between: "1 hour and 15 minutes" is one time.
var between = regexp.MustCompile(`^\.?,?\s*(?:and|plus)?\s*$`)

var amountNames = map[string]float64{"a": 1, "an": 1, "one": 1, "two": 2, "half an": 0.5, "½": 0.5, "¼": 0.25, "¾": 0.75, "⅓": 1. / 3, "⅔": 2. / 3}

func readAmount(s string) float64 {
	s = strings.ToLower(strings.TrimSpace(s))
	if n, ok := amountNames[s]; ok {
		return n
	}
	total := 0.0
	for sign, n := range amountNames {
		if rest, ok := strings.CutSuffix(s, sign); ok && len(sign) > 1 && sign[0] > 127 {
			s, total = rest, n
			break
		}
	}
	for _, x := range strings.Fields(s) {
		if a, b, ok := strings.Cut(x, "/"); ok {
			p, _ := strconv.ParseFloat(a, 64)
			q, _ := strconv.ParseFloat(b, 64)
			if q > 0 {
				total += p / q
			}
			continue
		}
		n, _ := strconv.ParseFloat(x, 64)
		total += n
	}
	return total
}

func readTimers(text string) []Timer {
	type found struct {
		from, to, seconds int
		label             string
	}
	var all []found
	at := 0
	for at < len(text) {
		m := timeIn.FindStringSubmatchIndex(text[at:])
		if m == nil {
			break
		}
		group := func(n int) string {
			if m[2*n] < 0 {
				return ""
			}
			return text[at+m[2*n] : at+m[2*n+1]]
		}
		unit, word := 60, "min"
		switch strings.ToLower(group(3))[0] {
		case 'h':
			unit, word = 3600, "hr"
		case 's':
			unit, word = 1, "sec"
		}
		low, high := readAmount(group(1)), readAmount(group(2))
		label := kitchen(low)
		if high > low {
			label += " to " + kitchen(high)
		}
		all = append(all, found{at + m[2], at + m[1], int(math.Round(low * float64(unit))), label + " " + word})
		at += m[1]
	}
	var out []Timer
	for i := 0; i < len(all); i++ {
		x := all[i]
		if i+1 < len(all) && strings.HasSuffix(x.label, "hr") && strings.HasSuffix(all[i+1].label, "min") && between.MatchString(text[x.to:all[i+1].from]) {
			i++
			x.seconds, x.label = x.seconds+all[i].seconds, x.label+" "+all[i].label
		}
		if x.seconds < 10 || x.seconds > longestTimer || slices.ContainsFunc(out, func(t Timer) bool { return t.Seconds == x.seconds }) {
			continue
		}
		out = append(out, Timer{x.label, x.seconds})
	}
	return out
}

// kitchen writes an amount as somebody measures it: to the nearest eighth or
// third, and whole from 20 up.
func kitchen(n float64) string {
	if n >= 20 {
		return fmt.Sprintf("%.0f", n)
	}
	whole := math.Floor(n)
	best, name := 1.0, ""
	for _, f := range []struct {
		n    float64
		name string
	}{{0, ""}, {1. / 8, "1/8"}, {1. / 4, "1/4"}, {1. / 3, "1/3"}, {3. / 8, "3/8"}, {1. / 2, "1/2"}, {5. / 8, "5/8"}, {2. / 3, "2/3"}, {3. / 4, "3/4"}, {7. / 8, "7/8"}, {1, "+"}} {
		if d := math.Abs(n - whole - f.n); d < best-1e-9 {
			best, name = d, f.name
		}
	}
	if name == "+" {
		whole, name = whole+1, ""
	}
	switch {
	case whole == 0 && name == "": // a pinch: don't round it to nothing
		return grocery.Number(math.Max(n, 0.01))
	case whole == 0:
		return name
	case name == "":
		return fmt.Sprintf("%.0f", whole)
	}
	return fmt.Sprintf("%.0f %s", whole, name)
}

// cookLine writes a line of the ingredients with the amount for tonight. in is
// the recipe's own line; nil = it's a new one.
func cookLine(l VersionLine, in *mealie.Ingredient, scale float64) string {
	if in != nil && in.Food == nil {
		return oneLine(l.Food, 200) // only text: nothing in it to scale
	}
	unit, food := l.Unit, l.Food
	q := l.Quantity * scale
	if q > 1 {
		switch {
		case in != nil && in.Unit != nil && in.Unit.PluralName != "":
			unit = in.Unit.PluralName
		case measures[unit].unit != "" || slices.Contains([]string{"can", "jar", "packet", "clove", "slice"}, unit):
			unit += "s"
		}
		if in != nil && unit == "" && in.Food.PluralName != "" {
			food = in.Food.PluralName
		}
	}
	var out []string
	if q > 0 {
		out = append(out, kitchen(q))
	}
	s := strings.Join(append(out, strings.Fields(unit+" "+food)...), " ")
	if l.Note != "" {
		s += ", " + l.Note
	}
	return oneLine(s, 200)
}

var paragraph = regexp.MustCompile(`(?i)</p>|<br\s*/?>|\n[ \t]*\n`)

// cookSteps are the recipe's steps as they're cooked: without markup, and a
// step of several paragraphs in as many parts.
func cookSteps(r mealie.Recipe) []mealie.Step {
	var out []mealie.Step
	for _, s := range r.Instructions {
		title := plain(s.Title)
		for _, part := range paragraph.Split(html.UnescapeString(s.Text), -1) {
			if part = strings.ReplaceAll(plain(part), "**", ""); part != "" {
				out = append(out, mealie.Step{Title: title, Text: part})
				title = ""
			}
		}
	}
	return out
}

// Words that say little about which food it is.
var saysLittle = map[string]bool{"oil": true, "sauce": true, "powder": true, "seed": true, "leaf": true, "fresh": true, "ground": true, "dried": true,
	"large": true, "small": true, "medium": true, "red": true, "green": true, "white": true, "black": true, "yellow": true, "brown": true, "sweet": true,
	"hot": true, "whole": true, "clove": true, "water": true, "juice": true, "stock": true, "broth": true, "paste": true, "vinegar": true, "virgin": true,
	"extra": true, "purpose": true, "all": true, "free": true, "low": true, "sodium": true, "baby": true, "raw": true, "cooked": true, "frozen": true,
	"canned": true, "plain": true, "light": true, "dark": true, "heavy": true, "and": true, "for": true, "with": true, "the": true, "or": true, "of": true,
	"to": true, "taste": true, "chopped": true, "sliced": true, "minced": true, "grated": true, "optional": true, "serving": true, "piece": true, "bell": true,
	"cup": true, "tablespoon": true, "teaspoon": true, "tbsp": true, "tsp": true, "pound": true, "ounce": true, "gram": true, "can": true, "pinch": true}

// usedIn finds which foods a step uses, by their names: all of it ("chicken
// broth"), or a word that is enough to tell it from the others ("the broth").
func usedIn(step string, foods []string) []int {
	text := " " + plan.FoodWords(step) + " "
	names := make([]string, len(foods))
	last, count := make([]string, len(foods)), map[string]int{}
	var order []int
	for i, f := range foods {
		names[i] = plan.FoodWords(f)
		ws := strings.Fields(names[i])
		if len(ws) > 0 {
			last[i] = ws[len(ws)-1]
			count[last[i]]++
		}
		order = append(order, i)
	}
	// The longest names first, and out of the text once they're found: the
	// "chicken broth" in a step isn't the chicken.
	slices.SortStableFunc(order, func(a, b int) int { return len(names[b]) - len(names[a]) })
	hit := map[int]bool{}
	for _, i := range order {
		if n := " " + names[i] + " "; len(n) > 2 && strings.Contains(text, n) {
			hit[i] = true
		}
	}
	for _, i := range order {
		if hit[i] {
			text = strings.ReplaceAll(text, " "+names[i]+" ", " | ")
		}
	}
	for i := range foods {
		if hit[i] || names[i] == "" {
			continue
		}
		if count[last[i]] == 1 && len(last[i]) > 2 && strings.Contains(text, " "+last[i]+" ") {
			hit[i] = true
			continue
		}
		for _, w := range strings.Fields(names[i]) {
			if len(w) > 2 && !saysLittle[w] && strings.Contains(text, " "+w+" ") {
				hit[i] = true
				break
			}
		}
	}
	var out []int
	for i := range foods {
		if hit[i] {
			out = append(out, i)
		}
	}
	return out
}

// plainLines is a note as text that keeps its lines.
func plainLines(s string) string {
	var out []string
	for _, l := range strings.Split(paragraph.ReplaceAllString(s, "\n"), "\n") {
		if l = plain(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
