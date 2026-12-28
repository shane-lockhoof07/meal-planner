package plan

// Every food on the grocery list is one more thing to find and pay for, and
// fresh food is sold in more than one recipe needs. So a week costs more the
// more different foods it takes, and more again for fresh food that only one
// meal uses.

// Buy is a food a recipe puts on the grocery list.
type Buy struct {
	Food  string // the same for every wording of it
	Fresh bool   // what's left over spoils
}

const (
	eachItem  = 0.5 // for one step of Settings.FewerItems
	usedOnce  = 0.5 // fresh, and only one recipe uses it: this much of an item more
	mostNew   = 20  // about the longest list one recipe brings
	freshOnce = 1 + usedOnce
)

// basket has the foods as numbers: the solver adds up a week many times.
type basket struct {
	each    float64 // what an item costs; 0 = the list's length doesn't matter
	recipes [][]int
	fixed   map[int][]int
	fresh   []bool
	uses    []int // scratch, all zero between calls
}

func newBasket(p Problem) basket {
	b := basket{each: eachItem * float64(p.Settings.FewerItems), fixed: map[int][]int{}}
	ids := map[string]int{}
	number := func(buys []Buy) []int {
		var out []int
		for _, x := range buys {
			n, ok := ids[x.Food]
			if !ok {
				n = len(b.fresh)
				ids[x.Food] = n
				b.fresh = append(b.fresh, x.Fresh)
			}
			out = append(out, n)
		}
		return out
	}
	for _, r := range p.Recipes {
		b.recipes = append(b.recipes, number(r.Buys))
	}
	for i, r := range p.Fixed {
		if r != nil {
			b.fixed[i] = number(r.Buys)
		}
	}
	b.uses = make([]int, len(b.fresh))
	return b
}

// basketCost is what the week's shopping costs. A recipe that comes twice
// pays in full both times: a short list is no reason to repeat a meal.
func (s *solver) basketCost(a Plan) float64 {
	b := &s.basket
	if b.each == 0 {
		return 0
	}
	var ids [16]string
	var lists [16][]int
	seen, n := 0, 0.0
	for i := range Slots {
		r := s.at(a, i)
		if r == nil {
			continue
		}
		list, fixed := b.fixed[i]
		if !fixed {
			list = b.recipes[a[i]]
		}
		again := false
		for _, id := range ids[:seen] {
			again = again || id == r.Dish()
		}
		if again {
			for _, x := range list {
				if n++; b.fresh[x] {
					n += usedOnce
				}
			}
			continue
		}
		ids[seen], lists[seen] = r.Dish(), list
		seen++
		for _, x := range list {
			b.uses[x]++
			switch {
			case b.uses[x] == 1 && b.fresh[x]:
				n += freshOnce
			case b.uses[x] == 1:
				n++
			case b.uses[x] == 2 && b.fresh[x]:
				n -= usedOnce
			}
		}
	}
	for _, list := range lists[:seen] {
		for _, x := range list {
			b.uses[x] = 0
		}
	}
	return n * b.each
}

// ToBuy counts the different foods a week puts on the grocery list.
func ToBuy(week []*Recipe) int {
	seen := map[string]bool{}
	for _, r := range week {
		if r == nil {
			continue
		}
		for _, x := range r.Buys {
			seen[x.Food] = true
		}
	}
	return len(seen)
}
