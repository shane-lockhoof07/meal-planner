package plan

import (
	"regexp"
	"strings"
)

// Wish is what a request comes down to.
type Wish struct {
	Skip   bool
	Slot   int // -1 = any
	Recipe int // index in the recipes; -1 = none fits
	Reason string
	Kept   bool // the reason is something that is kept out
}

var (
	eatingOut = regexp.MustCompile(`(?i)\b(away|not (home|here)|no (dinner|lunch|cooking|meal)|skip|take-?out|travel(l?ing)?)\b|(^\s*|\b(eat|eating|go|going|are|be|we're|i'm|dinner|lunch|both|all|meal) )out\b`)
	useUp     = regexp.MustCompile(`(?i)\buse( it)? up\b`)
	wordRE    = regexp.MustCompile(`[a-z]+`)
	dayRE     = regexp.MustCompile(`(?i)\b(sun|mon|tue|tues|wed|thu|thur|thurs|fri|sat)(day|sday|nesday|rsday|urday)?\b`)
	stop      = map[string]bool{"the": true, "and": true, "with": true, "for": true, "some": true, "more": true, "please": true,
		"want": true, "would": true, "like": true, "love": true, "something": true, "recipe": true, "meal": true, "dinner": true,
		"lunch": true, "night": true, "next": true, "week": true, "make": true, "have": true, "use": true, "our": true, "that": true,
		"left": true, "try": true, "out": true, "over": true, "again": true, "can": true, "from": true, "this": true, "day": true, "new": true, "good": true}
)

// DayIn finds a weekday in a request: 0 = Sunday, -1 = none.
func DayIn(text string) int {
	m := dayRE.FindStringSubmatch(text)
	if m == nil {
		return -1
	}
	for i, d := range []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"} {
		if strings.HasPrefix(strings.ToLower(m[1]), d) {
			return i
		}
	}
	return -1
}

// SlotIn finds the meal a request talks about, -1 = any.
func SlotIn(text string) int {
	day := DayIn(text)
	if day < 0 {
		return -1
	}
	meal := "dinner"
	if strings.Contains(strings.ToLower(text), "lunch") {
		meal = "lunch"
	}
	for i, s := range Slots {
		if s.Day == day && s.Meal == meal {
			return i
		}
	}
	return -1
}

// Understand reads a request without a model: "out on Tuesday", the name of a
// recipe, or an ingredient to use up. Anything subtler needs the model.
func Understand(text string, recipes []Recipe) Wish {
	w := Wish{Slot: SlotIn(text), Recipe: -1}
	if eatingOut.MatchString(text) && !useUp.MatchString(text) {
		if w.Slot >= 0 {
			w.Skip = true
		} else {
			w.Reason = "I can't tell which day that is."
		}
		return w
	}
	var want []string
	for _, x := range wordRE.FindAllString(strings.ToLower(dayRE.ReplaceAllString(text, " ")), -1) {
		if len(x) >= 3 && !stop[x] {
			want = append(want, singular(x))
		}
	}
	if len(want) == 0 {
		w.Reason = "No recipe or day in it that I recognise."
		return w
	}
	best, kept := 0.0, ""
	for i, r := range recipes {
		name := bag(r.Name)
		foods := bag(strings.Join(r.Foods, " "))
		score, all := 0.0, true
		for _, x := range want {
			switch {
			case name[x]:
				score += 2
			case foods[x]:
				score++
			default:
				all = false
			}
		}
		if score /= float64(len(want)); r.Taste.Disliked {
			score -= 0.9 // only when nothing else answers it as well
		}
		if why := r.Kept.Out(); why != "" {
			if all && kept == "" {
				kept = NotPlanned(r)
			}
			continue
		}
		if all && score > best {
			best, w.Recipe = score, i
		}
	}
	if w.Recipe < 0 {
		if w.Reason = "No recipe in Mealie matches this yet."; kept != "" {
			w.Reason, w.Kept = kept, true
		}
	}
	return w
}

// NotPlanned says why a recipe that was asked for isn't planned.
func NotPlanned(r Recipe) string {
	return r.Name + " isn't planned: " + r.Kept.Out() + "."
}

func bag(s string) map[string]bool {
	out := map[string]bool{}
	for _, x := range wordRE.FindAllString(strings.ToLower(s), -1) {
		out[singular(x)] = true
	}
	return out
}

func singular(w string) string {
	switch {
	case len(w) > 4 && strings.HasSuffix(w, "oes"):
		return w[:len(w)-2]
	case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss"):
		return w[:len(w)-1]
	}
	return w
}
