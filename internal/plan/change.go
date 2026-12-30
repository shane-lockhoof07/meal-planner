package plan

import (
	"fmt"
	"regexp"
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

var (
	dairy = words(`milk|butter|cream|cheese|yogurt|yoghurt|mozzarella|parmesan|feta|cheddar|ricotta|ghee|half-and-half|creme fraiche|mascarpone|halloumi|paneer|queso`)
	// These have the word in them and no dairy.
	notDairy = words(`coconut milk|coconut cream|coconut yogurt|coconut yoghurt|seed butter|almond milk|oat milk|soy milk|peanut butter|almond butter|cashew butter|butternut squash|butter lettuce|butter bean|cream of tartar`)
	// Meat and fish that no weekly target counts.
	otherMeat = words(`gelatin|lard|suet|tallow|worcestershire|meat|meatball|rabbit|goose|liver`)
	otherFish = words(`oyster|octopus|calamari|crawfish|crayfish|monkfish|flounder|caviar`)
	// These have the word in them and no meat or fish.
	notMeat  = words(`goat(?:'?s|’s)? (?:cheese|milk|yogurt|yoghurt|butter)|oyster mushroom|oyster cracker|coconut meat`)
	nuts     = words(`nut|peanut|walnut|hazelnut|almond|pecan|cashew|pistachio|macadamia`)
	oyster   = words(`oyster`)
	wheat    = words(`wheat|flour|bread|breadcrumb|panko|pasta|spaghetti|penne|linguine|fettuccine|macaroni|rigatoni|orzo|couscous|noodle|flour tortilla|bun|pita|naan|bulgur|farro|barley|seitan|gnocchi|cracker|soy sauce`)
	soyFoods = words(`soy|soy sauce|tamari|tofu|tempeh|edamame|miso`)
	sesame   = words(`sesame|tahini|hummus|halva`)
	berries  = words(`berry|berries|strawberry|strawberries|blueberry|blueberries|raspberry|raspberries|blackberry|blackberries|cranberry|cranberries`)
)

// MeatFree: nothing in it is, or is made from, meat or fish. Unlike the
// features, this counts broth and fish sauce.
func (r Recipe) MeatFree() bool {
	for _, f := range r.Foods {
		if strings.Contains(f, "vegetable") || strings.Contains(f, "vegan") || strings.Contains(f, "vegetarian") {
			continue
		}
		f = notMeat.ReplaceAllString(f, "")
		for _, re := range []interface{ MatchString(string) bool }{oily, fish, shellfish, poultry, beef, pork, lamb, processed, otherMeat, otherFish} {
			if re.MatchString(f) {
				return false
			}
		}
	}
	return true
}

// HasFood: does the recipe have this food in it? A few words name a group:
// meat, fish, dairy, pasta, nuts, berries. It reads ingredient names, so it
// can miss one: a help in choosing, not advice for an allergy.
func (r Recipe) HasFood(food string) bool {
	food = foodWords(food)
	if food == "" {
		return false
	}
	anyOf := func(re *regexp.Regexp) bool { return slices.ContainsFunc(r.Foods, re.MatchString) }
	switch food {
	case "meat":
		return !r.MeatFree()
	case "fish", "seafood":
		return r.Features["fish"] || slices.ContainsFunc(r.Foods, func(f string) bool {
			return !derived.MatchString(f) && otherFish.MatchString(notMeat.ReplaceAllString(f, ""))
		})
	case "nut":
		return anyOf(nuts)
	case "sesame":
		return anyOf(sesame)
	case "berry":
		return anyOf(berries)
	case "shellfish":
		return anyOf(shellfish) || anyOf(oyster)
	case "wheat":
		return anyOf(wheat)
	case "soy":
		return anyOf(soyFoods)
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
	// Whole words: "egg" isn't in eggplant, nor "ham" in graham crackers.
	for _, s := range append([]string{r.Name, r.Grain, r.Protein}, r.Foods...) {
		if strings.Contains(" "+foodWords(s)+" ", " "+food+" ") {
			return true
		}
	}
	return false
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
