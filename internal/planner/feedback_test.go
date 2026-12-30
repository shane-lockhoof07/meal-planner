package planner

import (
	"context"
	"testing"
	"time"

	"meal-planner/internal/plan"
)

func TestTheNextDraftGoesByFeedback(t *testing.T) {
	f, h := withHome(t)
	ctx := context.Background()
	draft(t, f)
	bad, small := h.at("2026-12-20", "lunch"), h.at("2026-12-20", "dinner")
	say := func(id, liked, size string) {
		t.Helper()
		if err := f.p.SaveFeedback(ctx, MealSaid{"2026-12-10", "dinner", id, 1}, liked, size); err != nil {
			t.Fatal(err)
		}
	}
	say(bad, "no", "")
	say(small, "yes", "small")
	draft(t, f)
	seen := false
	for _, e := range h.entries {
		if e.RecipeID == bad {
			t.Error("planned again although they didn't like it")
		}
		if e.RecipeID != small {
			continue
		}
		seen = true
		for _, s := range plan.Slots {
			day, _ := time.Parse(dateOnly, e.Date)
			if s.Meal == e.Type && s.Day == int(day.Weekday()) && e.RecipeScale <= plan.Scale(s, 3, 4) {
				t.Errorf("%s makes no more than usual: %v", s.Key, e.RecipeScale)
			}
		}
	}
	if !seen {
		t.Error("what they liked is gone")
	}
	// A change of mind counts.
	say(bad, "yes", "")
	w, err := f.p.readWeek(ctx, testWeek)
	if err != nil {
		t.Fatal(err)
	}
	if x := w.taste[bad]; !x.Liked || x.Disliked {
		t.Errorf("%+v", x)
	}
}
