package demo

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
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

	// The swap to look at can be used and kept, as a recipe of its own.
	m := planner.CookMeal{Date: now.Format("2006-01-02"), Meal: planner.MealNow, RecipeID: "chickpea-curry"}
	if _, err := p.SaveMyVersion(ctx, m, ""); err == nil {
		t.Error("saved a version with nothing changed")
	}
	if err := p.AnswerOffer(ctx, m, 1, true); err != nil {
		t.Fatal(err)
	}
	id, err := p.SaveMyVersion(ctx, m, "")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := p.SaveMyVersion(ctx, m, "Another"); err != nil || again != id {
		t.Error("saved twice:", again, err)
	}
	mine, err := p.Cook(ctx, planner.CookMeal{Date: m.Date, Meal: m.Meal, RecipeID: id})
	if err != nil || mine.Name != "Chickpea curry with kale" || len(mine.Lines) != 5 || mine.Lines[2].Text != "4 ounces kale, stems out, sliced thin" || !strings.Contains(mine.Steps[3].Text, "kale") {
		t.Errorf("%+v %v", mine, err)
	}
	if v, err := p.Cook(ctx, planner.CookMeal{Date: "2026-12-30", Meal: m.Meal, RecipeID: m.RecipeID}); err != nil || v.Lines[2].Text != "5 ounces spinach" {
		t.Errorf("the recipe itself changed: %+v %v", v.Lines, err)
	}
	if copies, err := st.RecipeCopies(ctx); err != nil || copies[id] != "chickpea-curry" {
		t.Error(copies, err)
	}

	// Adding a recipe, changing it for good, and thinking better of it.
	id, err = p.ImportRecipe(ctx, "https://recipes.example/chicken-and-rice/")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := p.ImportRecipe(ctx, "http://recipes.example/chicken-and-rice#comments"); err != nil || again != id {
		t.Error("imported twice:", again, err)
	}
	if _, err := p.ImportRecipe(ctx, "https://recipes.example/about.html"); !errors.Is(err, planner.ErrNoRecipe) {
		t.Error(err)
	}
	was, err := p.RecipeText(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	edit := was
	edit.Name, edit.Ingredients, edit.Minutes = "Chicken with peas", strings.Replace(was.Ingredients, "2 carrot", "3 cup pea", 1), "40"
	if err := p.EditRecipe(ctx, edit); err != nil {
		t.Fatal(err)
	}
	if err := p.EditRecipe(ctx, edit); !errors.Is(err, planner.ErrStale) {
		t.Error("saved over somebody else's edit:", err)
	}
	r, err := p.Recipe(ctx, id)
	if err != nil || r.Name != edit.Name || r.Minutes != 40 || !r.CanUndo || len(r.Lines) != 4 || r.Lines[2].Text != "3 cups pea" {
		t.Errorf("%+v %v", r, err)
	}
	if cards, err := p.FindRecipes(ctx, "peas chicken"); err != nil || len(cards) != 1 || cards[0].ID != id {
		t.Errorf("%+v %v", cards, err)
	}
	if err := p.UndoEdit(ctx, id); err != nil {
		t.Fatal(err)
	}
	if now, err := p.RecipeText(ctx, id); err != nil || now != was {
		t.Errorf("%+v, was %+v %v", now, was, err)
	}
	if err := p.UndoEdit(ctx, id); !errors.Is(err, planner.ErrGone) {
		t.Error(err)
	}
	if b, kind, err := p.Picture(ctx, id, false); err != nil || kind != "image/png" || len(b) == 0 {
		t.Error(kind, err)
	}

	// A database in use is left alone.
	if err := Seed(ctx, p, now); err == nil {
		t.Fatal("seeded a database that is in use")
	}
}
