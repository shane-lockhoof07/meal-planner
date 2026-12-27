package demo

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"meal-planner/internal/crypto"
	"meal-planner/internal/mealie"
	"meal-planner/internal/planner"
	"meal-planner/internal/schedule"
	"meal-planner/internal/store"
	"meal-planner/internal/vikunja"
	"meal-planner/internal/web"
)

func TestDemo(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := store.ResetForTests(ctx, st); err != nil {
		t.Fatal(err)
	}
	keys, err := crypto.Parse("1:" + crypto.NewKey())
	if err != nil {
		t.Fatal(err)
	}
	url, err := Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p := &planner.Planner{Store: st, Keys: keys, Vikunja: vikunja.New(url), Mealie: mealie.New(url), Defaults: Settings(),
		RequestsProject: "Meal requests", GroceriesProject: "Groceries", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	// The plan is seeded by its week, so a fixed day tests one fixed plan.
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	if err := Seed(ctx, p, now); err != nil {
		t.Fatal(err)
	}
	if _, hash, err := st.PasswordHash(ctx, Name); err != nil {
		t.Fatal(err)
	} else if ok, err := web.VerifyPassword(hash, Password); err != nil || !ok {
		t.Fatalf("the published password doesn't work: %v %v", ok, err)
	}
	this, next := schedule.ThisWeek(now), schedule.Week(now)
	for _, week := range []string{this, next} {
		v, err := p.View(ctx, week)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range v.Days {
			if d.Dinner == nil || d.Dinner.Kind == "open" {
				t.Errorf("%s has no dinner", d.Date)
			}
		}
		for _, x := range v.Targets {
			if !x.OK {
				t.Errorf("week of %s: %s not met (has %d)", week, x.Label, x.Have)
			}
		}
		if len(v.Unparsed) > 0 {
			t.Errorf("not split: %v", v.Unparsed)
		}
	}
	// Seed made this week's list already: asking again changes nothing.
	if r, err := p.UpdateGroceries(ctx, this); err != nil || r.Items == 0 || r.Created+r.Updated+r.Removed+r.LeftAlone > 0 {
		t.Errorf("groceries again: %+v, %v", r, err)
	}
	// Changing a meal goes through the stand-in too.
	if err := p.SetMeal(ctx, next, "tue-dinner", "tofu-stir-fry", ""); err != nil {
		t.Error(err)
	}

	// The version to look at can be used, and is a recipe of its own then.
	all, err := st.Versions(ctx)
	if err != nil || len(all) != 1 {
		t.Fatalf("%v %v", all, err)
	}
	x, err := p.Version(ctx, all[0].ID)
	if err != nil || x.Stale || x.Meal != "Monday dinner" || len(x.After) != 5 {
		t.Fatalf("%+v %v", x, err)
	}
	if err := p.AcceptVersion(ctx, all[0].ID, now.Format("2006-01-02")); err != nil {
		t.Fatal(err)
	}
	if v, err := p.View(ctx, next); err != nil || v.Days[1].Dinner.Name != "Chickpea curry (premade)" || v.Days[1].Dinner.Minutes != 15 {
		t.Errorf("%+v %v", v.Days[1].Dinner, err)
	}

	// A database in use is left alone.
	if err := Seed(ctx, p, now); err == nil {
		t.Fatal("seeded a database that is in use")
	}
}
