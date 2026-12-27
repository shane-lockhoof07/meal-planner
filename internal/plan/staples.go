package plan

import (
	"regexp"
	"slices"
)

// A staple is something you can cook once and eat over a few days: a protein
// or a carb. The scoring and the "Cook ahead" list both go by StapleOf, so a
// batch the rules are happy with always has something on that list.

var (
	// Named after a staple, but nothing to cook a pot of. Risotto rice and
	// filled pasta are cooked with their dish.
	notStaple = words(`flour|starch|sprout|cracker|crumb|chip|paper|wrapper|wine|milk|cheese|water|syrup|soup|cauliflower rice|riced cauliflower|rice cake|refried bean|arborio rice|lasagna|deli|jerky|bacon|ham|egg white|egg yolk`)
	ground    = words(`ground|minced|mince`)
)

// The first that matches names the staple. What can't be cooked together
// stays apart: ground beef and a roast, black beans and white ones.
var staples = []struct {
	name string
	re   *regexp.Regexp
}{
	{"sausage", words(`sausage|chorizo`)}, {"chicken", words(`chicken`)}, {"turkey", words(`turkey`)},
	{"beef", beef}, {"pork", words(`pork`)}, {"lamb", words(`lamb`)}, {"tofu", words(`tofu`)}, {"tempeh", words(`tempeh`)},
	{"lentils", words(`lentil`)}, {"chickpeas", words(`chickpea|garbanzo`)},
	{"black beans", words(`black bean|beans?, black`)}, {"kidney beans", words(`kidney bean|beans?, kidney`)},
	{"pinto beans", words(`pinto bean|beans?, pinto`)},
	{"white beans", words(`white bean|cannellini bean|cannellini|great northern bean|navy bean|beans?, white`)},
	{"beans", words(`bean`)},
	{"quinoa", words(`quinoa`)}, {"farro", words(`farro`)}, {"bulgur", words(`bulgur`)}, {"barley", words(`barley`)},
	{"couscous", words(`couscous`)}, {"rice noodles", words(`rice noodle|rice vermicelli|rice stick`)},
	{"noodles", words(`noodle|ramen|udon|soba`)}, {"rice", words(`rice`)},
	{"pasta", words(`pasta|spaghetti|penne|linguine|fettuccine|macaroni|rigatoni|orzo`)},
	{"sweet potatoes", words(`sweet potato|sweet potatoes`)}, {"potatoes", words(`potato|potatoes`)},
}

// IsFish: fish and shellfish are best cooked fresh, so they're never a staple.
func IsFish(food string) bool {
	return oily.MatchString(food) || fish.MatchString(food) || shellfish.MatchString(food)
}

// StapleOf names the staple a food (in lower case) is, "" for none.
func StapleOf(food string) string {
	food = notLegume.ReplaceAllString(food, "")
	if IsFish(food) || derived.MatchString(food) || notStaple.MatchString(food) {
		return ""
	}
	for _, s := range staples {
		if s.re.MatchString(food) {
			switch s.name {
			case "chicken", "turkey", "beef", "pork", "lamb":
				if ground.MatchString(food) {
					return "ground " + s.name
				}
			}
			return s.name
		}
	}
	return ""
}

func staplesIn(foods []string) []string {
	var out []string
	for _, f := range foods {
		if s := StapleOf(f); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

const (
	noStaple  = 14 // a batch with nothing to cook once: like a missed target
	oneIsLeft = 4  // two dinners share a staple and the third doesn't
)

// batches lists the slots of each batch.
var batches = func() [][]int {
	var out [][]int
	at := map[string]int{}
	for i, s := range Slots {
		if s.Batch == "" {
			continue
		}
		n, ok := at[s.Batch]
		if !ok {
			n = len(out)
			at[s.Batch], out = n, append(out, nil)
		}
		out[n] = append(out[n], i)
	}
	return out
}()

// doubtPicks: a model's picks that leave a batch nothing to cook once count
// for little. Mending such a batch can take two changes, and at full price
// they would cost more than the batch is worth.
func (s *solver) doubtPicks() {
	if len(s.Picks) == 0 {
		return
	}
	picked := make(Plan, len(Slots))
	for i := range picked {
		picked[i] = -1
		if r, ok := s.Picks[i]; ok {
			picked[i] = r
		}
		if r, ok := s.Locked[i]; ok {
			picked[i] = r
		}
	}
	for _, b := range batches {
		if s.batchCost(picked, b) >= noStaple {
			for _, i := range b {
				s.pickCost[i] = 2
			}
		}
	}
}

// batchCost is what a batch costs for dinners that can't share a pot. One
// recipe twice isn't sharing: that has its own price.
func (s *solver) batchCost(a Plan, batch []int) float64 {
	var buf [4]*Recipe
	rs := buf[:0]
	for _, i := range batch {
		r := s.at(a, i)
		if r != nil && !slices.ContainsFunc(rs, func(o *Recipe) bool { return o.Dish() == r.Dish() }) {
			rs = append(rs, r)
		}
	}
	if len(rs) < 2 {
		return 0 // nothing to share with
	}
	most := 0
	for x, r := range rs {
		for _, st := range r.Staples {
			n := 1
			for _, o := range rs[x+1:] {
				if slices.Contains(o.Staples, st) {
					n++
				}
			}
			most = max(most, n)
		}
	}
	switch {
	case most < 2:
		return noStaple
	case most < len(rs):
		return oneIsLeft
	}
	return 0
}
