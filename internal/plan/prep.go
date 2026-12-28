package plan

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Some recipes start long before the cooking does: beans that soak for a
// night, meat that marinates. A recipe's own total time often leaves that
// out, so it's read from the steps.

// Prep is something to start ahead, and how long it then waits.
type Prep struct {
	What string `json:"what"`
	Wait int    `json:"wait"`           // minutes
	Step int    `json:"step,omitempty"` // of the recipe, from 1; 0 = not from one
}

const (
	shortestWait = 30      // minutes; a shorter wait is part of the cooking
	LongestWait  = 3 * day // what anything may wait
	overnight    = 8 * 60
	unknownTime  = 45 // for a recipe that doesn't say how long it takes
	day          = 24 * 60

	// Nobody starts a soak at four in the morning: what falls in the night is
	// for the evening before it.
	wakes, sleeps, evening = 7 * 60, 22 * 60, 20 * 60

	tooEarly = 30 // what a meal costs that has to be started before the shopping
)

var (
	ahead = regexp.MustCompile(`(?i)\b(soak(?:ed|ing)?|marinat(?:e|ed|ing)|brin(?:e|ed|ing)|thaw(?:ed|ing)?|defrost(?:ed|ing)?|refrigerat(?:e|ed|ing)|chill(?:ed|ing)?|freez(?:e|ing)|proof|proving|rise|overnight)\b`)
	// About what is left over, or something that isn't needed.
	notAhead = regexp.MustCompile(`(?i)\b(leftovers?|stores?|storing|storage|keeps? (?:well|for|in)|airtight|optional|if desired|if you like|make[- ]ahead|chilled? (?:wine|water|chilli?e?s?)|freezes? well)\b`)
	howLong  = regexp.MustCompile(`(?i)(up to |max(?:imum)? )?(\d+(?:\.\d+)?|an?|one|two|three|four|six|eight|twelve|half an)\s*(?:(?:-|–|to|or)\s*\d+(?:\.\d+)?\s*)?-?\s*(minutes?|mins?|hours?|hrs?|days?)\b`)
	aNight   = regexp.MustCompile(`(?i)\b(overnight|the (?:night|day|evening) before|a day ahead)\b`)
	sentence = regexp.MustCompile(`[.!?;]\s+|\n+`)
	aside    = regexp.MustCompile(`\s*\([^)]*\)?`)
	numbers  = map[string]float64{"a": 1, "an": 1, "one": 1, "two": 2, "three": 3, "four": 4, "six": 6, "eight": 8, "twelve": 12, "half an": 0.5}
)

// waits finds how long a sentence says something waits; 0 = it doesn't say.
func waits(s string) int {
	for _, m := range howLong.FindAllStringSubmatch(s, -1) {
		if m[1] != "" {
			continue // "up to 3 days" is how long it may, not how long it must
		}
		n, ok := numbers[strings.ToLower(m[2])]
		if !ok {
			n, _ = strconv.ParseFloat(m[2], 64)
		}
		switch strings.ToLower(m[3])[0] {
		case 'h':
			n *= 60
		case 'd':
			n *= day
		}
		return int(n)
	}
	if aNight.MatchString(s) {
		return overnight
	}
	return 0
}

// ReadPrep finds what to start ahead by the words of a recipe's steps, and of
// its ingredients ("chickpeas, soaked overnight") where no step says it.
func ReadPrep(steps, ingredients []string) []Prep {
	var out []Prep
	find := func(text string, step int) {
		for _, s := range sentence.Split(text, -1) {
			if !ahead.MatchString(s) || notAhead.MatchString(s) {
				continue
			}
			w := waits(s)
			if w < shortestWait || w > LongestWait {
				continue
			}
			what := strings.Trim(strings.Join(strings.Fields(aside.ReplaceAllString(s, "")), " "), " .,;:")
			if r := []rune(what); len(r) > 100 {
				what = strings.TrimSpace(string(r[:99])) + "…"
			}
			out = append(out, Prep{what, w, step})
		}
	}
	for i, s := range steps {
		find(s, i+1)
	}
	// An ingredient comes first: "puff pastry, thawed overnight". Unless a
	// step says the same already.
	said := map[string]bool{}
	for _, x := range out {
		for _, v := range ahead.FindAllString(steps[x.Step-1], -1) {
			said[kind(v)] = true
		}
	}
	inSteps := out
	out = nil
	for _, s := range ingredients {
		if v := ahead.FindString(s); v != "" && !said[kind(v)] {
			find(s, 0)
		}
	}
	return append(out, inSteps...)
}

// kind is the same for "soak" and "soaked", and for the words for thawing.
func kind(verb string) string {
	v := strings.ToLower(verb)[:4]
	if v == "defr" {
		return "thaw"
	}
	return v
}

// Clock reads "18:00" as minutes since midnight.
func Clock(s string) (int, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return 0, fmt.Errorf("%q must be a time like 18:00", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}

func (s Settings) eats(meal string) int {
	at, def := s.DinnerAt, 18*60
	if meal == "lunch" {
		at, def = s.LunchAt, 12*60
	}
	if n, err := Clock(at); err == nil {
		return n
	}
	return def
}

// PrepStarts says when to start each of a recipe's preps for a meal, in
// minutes from the week's first midnight; before it they are negative. They
// are taken to follow each other, and the cooking to follow them: too early
// does less harm than too late.
func (r Recipe) PrepStarts(st Settings, sl Slot) []int {
	at := sl.Day*day + st.eats(sl.Meal) - r.Minutes
	if r.Minutes == 0 {
		at -= unknownTime
	}
	out := make([]int, len(r.Prep))
	for i := len(r.Prep) - 1; i >= 0; i-- {
		at = awake(at - r.Prep[i].Wait)
		out[i] = at
	}
	return out
}

func awake(at int) int {
	switch m := ((at % day) + day) % day; {
	case m < wakes:
		return at - m - day + evening
	case m >= sleeps:
		return at - m + evening
	}
	return at
}

// BeforeShopping: would this meal have to be started before the household has
// been to the shop, on the Saturday before the week?
func (r Recipe) BeforeShopping(st Settings, sl Slot) bool {
	if len(r.Prep) == 0 {
		return false
	}
	shop, err := Clock(st.ShopBy)
	if err != nil {
		return false
	}
	return r.PrepStarts(st, sl)[0] < shop-day
}

// LocalTime is a moment of the week that starts on sunday, by the clock on
// the wall there.
func LocalTime(sunday time.Time, minutes int, loc *time.Location) time.Time {
	return time.Date(sunday.Year(), sunday.Month(), sunday.Day(), 0, minutes, 0, 0, loc)
}

// ForHowLong writes minutes as people say them.
func ForHowLong(minutes int) string {
	if minutes < 90 && minutes != 60 {
		return fmt.Sprintf("%d minutes", minutes)
	}
	h := strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", float64(minutes)/60), "0"), ".")
	if h == "1" {
		return "1 hour"
	}
	return h + " hours"
}
