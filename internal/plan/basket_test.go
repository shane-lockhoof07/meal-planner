package plan

import (
	"fmt"
	"math/rand"
	"testing"
)

// cupboard has recipes that each buy a few of 60 foods. As in a kitchen, some
// foods are in many recipes and most are in one or two.
func cupboard(n int) []Recipe {
	rng := rand.New(rand.NewSource(7))
	often := rand.NewZipf(rng, 1.2, 6, 59)
	carbs := []string{"rice", "pasta", "potatoes", "quinoa"}
	var out []Recipe
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("r%02d", i)
		r := Recipe{ID: id, Name: id, Minutes: 25, Features: map[string]bool{}, Staples: []string{carbs[i%4]}}
		if i%3 == 0 {
			r.DaysAgo = 1 + rng.Intn(28)
		}
		has := map[uint64]bool{}
		for len(has) < 6+i%5 {
			if f := often.Uint64(); !has[f] {
				has[f] = true
				r.Buys = append(r.Buys, Buy{fmt.Sprintf("food:%d", f), f%2 == 0})
			}
		}
		out = append(out, r)
	}
	return out
}

func planOf(p Problem, a Plan) (week []*Recipe, kinds int) {
	seen := map[string]bool{}
	for _, r := range a {
		if r < 0 {
			week = append(week, nil)
			continue
		}
		week = append(week, &p.Recipes[r])
		seen[p.Recipes[r].ID] = true
	}
	return week, len(seen)
}

func TestShorterList(t *testing.T) {
	var sum, lately [4]int
	for seed := 0; seed < 3; seed++ {
		for level := 0; level <= 3; level++ {
			st := Defaults()
			st.FewerItems = level
			p := Problem{Recipes: cupboard(30), Settings: st, Seed: fmt.Sprint(seed)}
			week, kinds := planOf(p, Solve(p))
			if kinds != len(Slots) {
				t.Errorf("seed %d, level %d: only %d different recipes", seed, level, kinds)
			}
			sum[level] += ToBuy(week)
			for _, r := range week {
				if r.DaysAgo > 0 && r.DaysAgo <= 14 {
					lately[level]++
				}
			}
		}
	}
	t.Logf("things to buy in 3 weeks, by level: %v; eaten in the two weeks before: %v", sum, lately)
	if sum[1] >= sum[0] || sum[2] >= sum[1] || sum[3] > sum[2] {
		t.Errorf("the list isn't shorter: %v", sum)
	}
}

// Too few recipes: a short list must not make more repeats, or open meals.
func TestShortListKeepsVariety(t *testing.T) {
	for _, n := range []int{4, 5, 7, 9} {
		var before int
		for level := 0; level <= 3; level++ {
			st := Defaults()
			st.FewerItems = level
			p := Problem{Recipes: cupboard(n), Settings: st, Seed: "x"}
			week, kinds := planOf(p, Solve(p))
			open, times := 0, map[string]int{}
			for _, r := range week {
				if r == nil {
					open++
				} else if times[r.ID]++; times[r.ID] > 2 {
					t.Errorf("%d recipes, level %d: %s comes %d times", n, level, r.ID, times[r.ID])
				}
			}
			if level == 0 {
				before = open
			}
			if kinds != n || open > before {
				t.Errorf("%d recipes, level %d: %d kinds, %d open (was %d)", n, level, kinds, open, before)
			}
		}
	}
}

func TestBasketScratchIsClean(t *testing.T) {
	p := Problem{Recipes: cupboard(12), Settings: Defaults()}
	s := newSolver(p)
	a := Plan{0, 1, 2, 0, 3, 4, 5, 6, -1}
	first := s.basketCost(a)
	if again := s.basketCost(a); again != first || first == 0 {
		t.Errorf("%v, then %v", first, again)
	}
}
