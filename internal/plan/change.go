package plan

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// RepeatDays: a changed meal isn't one that was eaten this recently.
const RepeatDays = 14

// Limit is how many minutes a meal may take; 0 = no limit.
func (s Settings) Limit(sl Slot) int {
	switch {
	case sl.Reheat:
		return s.ReheatMin
	case sl.Day >= 1 && sl.Day <= 5:
		return s.WeeknightMin
	}
	return 0
}

// Breaks lists the rules that changing a week from before to after would
// break. What was wrong before the change isn't held against it, and neither
// is a target missed because a meal isn't cooked at all: somebody asked for
// that. Both weeks have a recipe for each of Slots, nil for none.
func Breaks(st Settings, before, after []*Recipe) []string {
	var out []string
	uses, used := map[string][]string{}, map[string]int{}
	for _, r := range before {
		if r != nil {
			used[r.Dish()]++
		}
	}
	for i, r := range after {
		if r != nil {
			uses[r.Dish()] = append(uses[r.Dish()], Slots[i].Name())
		}
	}
	avoid := split(st.Avoid)
	rest := append([]*Recipe{}, before...)
	said := map[string]bool{}
	for i, r := range after {
		if r == nil {
			rest[i] = nil
			continue
		}
		if before[i] != nil && before[i].ID == r.ID {
			continue
		}
		name := Slots[i].Name()
		if l := st.Limit(Slots[i]); l > 0 && r.Minutes > l {
			out = append(out, fmt.Sprintf("%s takes %d minutes, and %s has %d at most", r.Name, r.Minutes, name, l))
		}
		if r.BeforeShopping(st, Slots[i]) {
			out = append(out, fmt.Sprintf("%s for %s has to be started before the shopping is done", r.Name, name))
		}
		// Moving a meal within the week doesn't make it more of a repeat.
		if r.DaysAgo > 0 && r.DaysAgo <= RepeatDays && !planned(before, r.Dish()) {
			out = append(out, fmt.Sprintf("%s was eaten %d days before this week", r.Name, r.DaysAgo))
		}
		for _, f := range avoid {
			if r.Features[f] && !planned(before, r.Dish()) {
				out = append(out, fmt.Sprintf("%s has %s, which the household avoids", r.Name, strings.ReplaceAll(f, "_", " ")))
			}
		}
		if why := r.Kept.Out(); why != "" && !planned(before, r.Dish()) {
			out = append(out, fmt.Sprintf("%s can't be planned: %s", r.Name, why))
		}
		if len(uses[r.Dish()]) > max(1, used[r.Dish()]) && !said[r.Dish()] {
			said[r.Dish()] = true
			out = append(out, fmt.Sprintf("%s would be on %s", r.Name, strings.Join(uses[r.Dish()], " and ")))
		}
	}
	targets, _ := ParseTargets(st.Targets)
	was, now := Check(st, rest), Check(st, after)
	for i, t := range targets {
		if off(t, now[i].Have) > off(t, was[i].Have) {
			out = append(out, fmt.Sprintf("the weekly target %s, and this would make it %d", now[i].Label, now[i].Have))
		}
	}
	return out
}

func planned(week []*Recipe, id string) bool {
	for _, r := range week {
		if r != nil && r.Dish() == id {
			return true
		}
	}
	return false
}

// off is how far a count is from its target.
func off(t Target, n int) int {
	if n < t.Min {
		return t.Min - n
	}
	if t.Max >= 0 && n > t.Max {
		return n - t.Max
	}
	return 0
}

// MeatFree: nothing in it is, or is made from, meat or fish. Unlike the
// features, this counts broth and fish sauce.
func (r Recipe) MeatFree() bool { return !r.HasFood("meat") }

// HasFood: does the recipe have this food in it, or something made with it? A
// word can name a group (foods.go): meat, fish, dairy, pasta, nuts, berries. It
// reads ingredient names, so it can miss one: a help in choosing, not advice
// for an allergy.
func (r Recipe) HasFood(food string) bool {
	x := readFoodRule(food, DontUse)
	if x.plain == "" {
		return false
	}
	if x.group == pastaFoods && (r.Grain == "pasta" || r.Grain == "noodles") {
		return true
	}
	if slices.ContainsFunc(r.Foods, func(f string) bool { return x.find(f, false) != "" }) {
		return true
	}
	// Whole words: "egg" isn't in eggplant, nor "ham" in graham crackers.
	return x.group == nil && slices.ContainsFunc([]string{r.Name, r.Grain, r.Protein}, func(s string) bool { return x.find(s, false) != "" })
}

// IsOf: somebody who asks for this food would be served with the recipe. A
// spoon of fish sauce makes no fish dish.
func (r Recipe) IsOf(food string) bool {
	if g := readFoodRule(food, DontUse).group; g == fishFoods || g == seafoodFoods {
		r.Foods = slices.DeleteFunc(slices.Clone(r.Foods), derived.MatchString)
	}
	return r.HasFood(food)
}

// FoodWords writes a food so that one and several look the same: lower case,
// single spaces, plural endings cut. What's left needn't be a word ("olif"),
// as long as both sides are cut alike.
func FoodWords(s string) string { return foodWords(s) }

func foodWords(s string) string {
	ws := strings.FieldsFunc(strings.ToLower(s), func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsDigit(c) })
	for i, w := range ws {
		if len(w) > 3 && !strings.HasSuffix(w, "ss") {
			w = strings.TrimSuffix(w, "s")
		}
		for _, end := range [][2]string{{"ie", "y"}, {"oe", "o"}, {"she", "sh"}, {"che", "ch"}, {"sse", "ss"}, {"xe", "x"}, {"ve", "f"}} {
			if cut, ok := strings.CutSuffix(w, end[0]); ok && len(cut) > 1 {
				w = cut + end[1]
				break
			}
		}
		ws[i] = w
	}
	return strings.Join(ws, " ")
}
