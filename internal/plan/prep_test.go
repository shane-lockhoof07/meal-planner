package plan

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestReadPrep(t *testing.T) {
	for _, c := range []struct {
		step string
		wait int // 0 = nothing to start ahead
	}{
		{"Pour water over the beans. Soak overnight for 18 hours (longer in a cold kitchen).", 18 * 60},
		{"Refrigerate for at least 1 hour (or a whole night) before baking.", 60},
		{"Cover the barley with water and let it soak for 1 hour.", 60},
		{"Cover and marinate overnight.", 8 * 60},
		{"Marinate for 2-4 hours in the fridge.", 120},
		{"Marinate for 2 to 4 hours.", 120},
		{"Let the dough rise for half an hour.", 30},
		{"Thaw the shrimp the night before.", 8 * 60},
		{"Marinate for 20 minutes.", 0},
		{"Marinate for 20 minutes, or up to 24 hours.", 0},
		{"Simmer gently for 2 hours.", 0},
		{"Refrigerate leftovers for 3 days.", 0},
		{"Store in an airtight container; refrigerate for 4 days.", 0},
		{"Refrigerate for up to 3 days.", 0},
		{"Fry the chillies for 40 minutes.", 0},
		{"Chill until needed.", 0},
	} {
		got := ReadPrep([]string{"Chop.", c.step}, nil)
		if c.wait == 0 && len(got) > 0 || c.wait > 0 && (len(got) != 1 || got[0].Wait != c.wait || got[0].Step != 2) {
			t.Errorf("%q: %+v", c.step, got)
		}
	}
	if got := ReadPrep([]string{"Soak for 18 hours (longer is fine)."}, nil); got[0].What != "Soak for 18 hours" {
		t.Errorf("%q", got[0].What)
	}
	if got := ReadPrep([]string{"Blend."}, []string{"2 cups chickpeas, soaked overnight"}); len(got) != 1 || got[0].Wait != 8*60 {
		t.Errorf("from an ingredient: %+v", got)
	}
	if got := ReadPrep([]string{"Fill the pastry and chill for 30 minutes."}, []string{"1 sheet pastry, thawed overnight"}); len(got) != 2 || got[0].Wait != 8*60 {
		t.Errorf("the thawing comes first: %+v", got)
	}
	if got := ReadPrep([]string{"Soak the beans for 10 hours."}, []string{"2 cups beans, soaked overnight"}); len(got) != 1 || got[0].Step != 1 {
		t.Errorf("said twice: %+v", got)
	}
}

func TestPrepStarts(t *testing.T) {
	sunday := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	starts := func(r Recipe, slot string) string {
		var out []string
		for _, m := range r.PrepStarts(Defaults(), Slots[SlotIndex(slot)]) {
			out = append(out, LocalTime(sunday, m, time.UTC).Format("Mon 15:04"))
		}
		return strings.Join(out, ", ")
	}
	fritters := Recipe{Minutes: 50, Prep: []Prep{{What: "Soak", Wait: 18 * 60}, {What: "Chill", Wait: 60}}}
	if got := starts(fritters, "sun-lunch"); got != "Sat 16:10, Sun 10:10" {
		t.Error(got)
	}
	if got := starts(Recipe{Minutes: 105, Prep: []Prep{{Wait: 60}}}, "mon-dinner"); got != "Mon 15:15" {
		t.Error(got)
	}
	// Ten hours before lunch is the middle of the night.
	if got := starts(Recipe{Minutes: 60, Prep: []Prep{{Wait: 9 * 60}}}, "sat-lunch"); got != "Fri 20:00" {
		t.Error(got)
	}
	if got := starts(Recipe{Minutes: 60, Prep: []Prep{{Wait: 18 * 60}}}, "tue-dinner"); got != "Mon 20:00" {
		t.Error(got)
	}
}

func TestShoppingComesFirst(t *testing.T) {
	st := Defaults()
	lunch := Slots[SlotIndex("sun-lunch")]
	ok := Recipe{ID: "ok", Name: "Fritters", Minutes: 50, Prep: []Prep{{Wait: 18 * 60}}}
	early := Recipe{ID: "early", Name: "Cured fish", Minutes: 30, Prep: []Prep{{Wait: 36 * 60}}}
	if ok.BeforeShopping(st, lunch) || !early.BeforeShopping(st, lunch) || early.BeforeShopping(st, Slots[SlotIndex("tue-dinner")]) {
		t.Error("the wrong ones are too early")
	}
	// The rules only put it there for want of anything else.
	p := Problem{Settings: st, Seed: "x"}
	p.Recipes = append(p.Recipes, early)
	for _, id := range strings.Split("abcdefghij", "") {
		p.Recipes = append(p.Recipes, Recipe{ID: id, Name: id, Minutes: 20})
	}
	if a := Solve(p); a[SlotIndex("sun-lunch")] == 0 {
		t.Error("planned before the shopping")
	}
	week := make([]*Recipe, len(Slots))
	after := slices.Clone(week)
	after[SlotIndex("sun-lunch")] = &early
	if got := Breaks(st, week, after); len(got) != 1 || !strings.Contains(got[0], "shopping") {
		t.Error(got)
	}
}
