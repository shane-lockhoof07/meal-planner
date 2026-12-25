package plan

import (
	"fmt"
	"strings"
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
	uses := map[string][]string{}
	for i, r := range after {
		if r != nil {
			uses[r.ID] = append(uses[r.ID], Slots[i].Name())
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
		// Moving a meal within the week doesn't make it more of a repeat.
		if r.DaysAgo > 0 && r.DaysAgo <= RepeatDays && !planned(before, r.ID) {
			out = append(out, fmt.Sprintf("%s was eaten %d days before this week", r.Name, r.DaysAgo))
		}
		for _, f := range avoid {
			if r.Features[f] && !planned(before, r.ID) {
				out = append(out, fmt.Sprintf("%s has %s, which the household avoids", r.Name, strings.ReplaceAll(f, "_", " ")))
			}
		}
		if len(uses[r.ID]) > 1 && !said[r.ID] {
			said[r.ID] = true
			out = append(out, fmt.Sprintf("%s would be on %s", r.Name, strings.Join(uses[r.ID], " and ")))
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
		if r != nil && r.ID == id {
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

var (
	dairy = words(`milk|butter|cream|cheese|yogurt|yoghurt|mozzarella|parmesan|feta|cheddar|ricotta|ghee|half-and-half|creme fraiche|mascarpone|halloumi|paneer|queso`)
	// These have the word in them and no dairy.
	notDairy = words(`coconut milk|coconut cream|almond milk|oat milk|soy milk|peanut butter|almond butter|cashew butter|butternut squash|butter lettuce|butter bean|cream of tartar`)
	gelatin  = words(`gelatin|lard|anchovy|anchovies`)
)

// MeatFree: nothing in it is, or is made from, meat or fish. Unlike the
// features, this counts broth and fish sauce.
func (r Recipe) MeatFree() bool {
	for _, f := range r.Foods {
		if strings.Contains(f, "vegetable") || strings.Contains(f, "vegan") || strings.Contains(f, "vegetarian") {
			continue
		}
		for _, re := range []interface{ MatchString(string) bool }{oily, fish, shellfish, poultry, beef, pork, lamb, processed, gelatin} {
			if re.MatchString(f) {
				return false
			}
		}
	}
	return true
}

// HasFood: does the recipe have this food in it? A few words name a group:
// meat, fish, dairy, pasta. It reads ingredient names, so it can miss one: a
// help in choosing, not advice for an allergy.
func (r Recipe) HasFood(food string) bool {
	food = singular(strings.ToLower(strings.TrimSpace(food)))
	if food == "" {
		return false
	}
	switch food {
	case "meat":
		return !r.MeatFree()
	case "fish", "seafood":
		return r.Features["fish"]
	case "dairy":
		for _, f := range r.Foods {
			if dairy.MatchString(notDairy.ReplaceAllString(f, "")) {
				return true
			}
		}
		return false
	case "pasta", "noodle":
		if r.Grain == "pasta" || r.Grain == "noodles" {
			return true
		}
	}
	if strings.Contains(strings.ToLower(r.Name), food) || singular(r.Grain) == food || singular(r.Protein) == food {
		return true
	}
	for _, f := range r.Foods {
		if strings.Contains(f, food) {
			return true
		}
	}
	return false
}
