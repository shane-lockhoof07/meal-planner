// Package demo is the planner on made-up data (MEALS_DEMO=true): stand-ins
// for Mealie and Vikunja in memory, and two weeks planned by the real rules.
// Nothing leaves the machine: no model, no notifications.
package demo

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"meal-planner/internal/plan"
	"meal-planner/internal/planner"
	"meal-planner/internal/schedule"
	"meal-planner/internal/store"
	"meal-planner/internal/web"
)

// The sign-in, shown on the sign-in page.
const (
	Name     = "demo"
	Password = "demo-password"
)

func Settings() plan.Settings {
	s := plan.Defaults()
	s.Servings, s.Targets = 3, "fish>=2 dinners, legumes>=3, red_meat<=1"
	return s
}

// Seed sets up an empty database and plans this week and the next. It refuses
// a database that is in use, so demo mode can't touch a real one.
func Seed(ctx context.Context, p *planner.Planner, now time.Time) error {
	people, err := p.Store.People(ctx)
	if err != nil {
		return err
	}
	for _, service := range []string{"mealie", "vikunja"} {
		if _, err := p.Store.Connection(ctx, service); len(people) > 0 || err == nil {
			return errors.New("demo mode needs an empty database, and this one is in use")
		}
	}
	for _, service := range []string{"mealie", "vikunja"} {
		sealed, err := p.Keys.Seal(planner.ConnectionContext(service), "demo")
		if err != nil {
			return err
		}
		if err := p.Store.SetConnection(ctx, service, sealed); err != nil {
			return err
		}
	}
	if _, err := p.Store.AddPerson(ctx, Name); err != nil {
		return err
	}
	x, err := p.Store.PersonByName(ctx, Name)
	if err != nil {
		return err
	}
	hash, err := web.HashPassword(ctx, Password)
	if err != nil {
		return err
	}
	if err := p.Store.SetPassword(ctx, x.ID, hash); err != nil {
		return err
	}
	for _, w := range []struct {
		start string
		asks  []string
	}{
		{schedule.ThisWeek(now), []string{"Tacos on Friday"}},
		{schedule.Week(now), []string{"Chickpea curry on Monday", "Out on Friday"}},
	} {
		for _, a := range w.asks {
			if err := p.AddRequest(ctx, a); err != nil {
				return err
			}
		}
		if _, err := p.MakePlan(ctx, w.start, 0, true); err != nil {
			return err
		}
	}
	body, err := json.Marshal(curry)
	if err != nil {
		return err
	}
	if _, err := p.Store.SaveVersion(ctx, store.Version{RecipeID: "chickpea-curry", Kind: planner.Premade, Week: schedule.Week(now),
		MadeFrom: "1", State: "offered", Body: body}); err != nil {
		return err
	}
	if err := p.Rehearse(ctx, planner.CookMeal{Date: now.Format("2006-01-02"), Meal: planner.MealNow, RecipeID: "chickpea-curry"},
		"I forgot to buy the spinach. What can I use?", noSpinach); err != nil {
		return err
	}
	_, err = p.UpdateGroceries(ctx, schedule.ThisWeek(now))
	return err
}
