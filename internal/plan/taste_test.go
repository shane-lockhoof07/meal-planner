package plan

import "testing"

func TestScaleByTheServings(t *testing.T) {
	double, single := Slot{Leftovers: true}, Slot{}
	for _, c := range []struct {
		slot       Slot
		serves     float64
		size       string
		was, wants float64
	}{
		{double, 4, "", 1.5, 1.5}, {double, 4, "right", 1.5, 1.5},
		{double, 4, "small", 1.5, 2}, {double, 4, "big", 1.5, 1.25},
		{single, 4, "small", 0.75, 1}, {single, 4, "big", 0.75, 0.5}, // a quarter of so little is still a step
		{single, 8, "small", 0.5, 0.75}, {single, 8, "big", 0.5, 0.25},
		{double, 0, "small", 1.5, 2},
		{double, 4, "right", 2, 2},                             // somebody made more, and that was right
		{double, 4, "small", 2, 2.5},                           // or still too little
		{double, 4, "small", 3, 3}, {double, 4, "right", 9, 3}, // guests: not for every time
		{double, 4, "big", 0.75, 0.75},
		{single, 40, "big", 0.25, 0.25},
	} {
		r := Recipe{Servings: c.serves, Taste: Taste{Size: c.size, Made: Share(c.slot, 3, c.serves, c.was)}}
		if got := r.Scale(c.slot, 3); got != c.wants {
			t.Errorf("%+v: %v", c, got)
		}
	}
	// Said of a dinner with leftovers, used for one without.
	r := Recipe{Servings: 4, Taste: Taste{Size: "small", Made: Share(double, 3, 4, 1.5)}}
	if got := r.Scale(single, 3); got != 1 {
		t.Error(got)
	}
}

func TestDislikedIsLeftOut(t *testing.T) {
	p := Problem{Recipes: kitchen(), Settings: Defaults(), Seed: "x"}
	for i, r := range Solve(p) {
		if r >= 0 {
			p.Recipes[r].Taste.Disliked = true // the best of them
			p.Picks = map[int]int{i: r}        // and the model insists
			bad := r
			for _, got := range Solve(p) {
				if got == bad {
					t.Fatal("planned although they didn't like it")
				}
			}
			if s := Shortlist(p, 60, nil); len(s) != len(p.Recipes)-1 {
				t.Error("the model gets it to choose from:", len(s))
			}
			if s := Shortlist(p, 60, map[int]bool{bad: true}); len(s) != len(p.Recipes) {
				t.Error("asked for, but not on the list:", len(s))
			}
			if all := Alternatives(p, Solve(p), i); all[len(all)-1] != bad {
				t.Error("not the last of the alternatives")
			}
			p.Locked = map[int]int{i: bad}
			if Solve(p)[i] != bad {
				t.Error("somebody asked for it")
			}
			return
		}
	}
	t.Fatal("nothing planned")
}

func TestOnlyDislikedLeavesTheMealOpen(t *testing.T) {
	rs := kitchen()
	for i := range rs {
		rs[i].Taste.Disliked = true
	}
	for i, r := range Solve(Problem{Recipes: rs, Settings: Defaults(), Seed: "x"}) {
		if r >= 0 {
			t.Error(i, r)
		}
	}
}

func TestARequestPrefersWhatTheyLike(t *testing.T) {
	rs := []Recipe{{Name: "Lentil soup", Taste: Taste{Disliked: true}}, {Name: "Lentil curry"}}
	if w := Understand("lentil", rs); w.Recipe != 1 {
		t.Error(w)
	}
	if w := Understand("lentil soup", rs); w.Recipe != 0 {
		t.Error("asked for by name:", w)
	}
}
