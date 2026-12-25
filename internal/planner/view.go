package planner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
	"meal-planner/internal/schedule"
	"meal-planner/internal/store"
)

// Meal is one line of the week, for people to read.
type Meal struct {
	Slot      string `json:"-"` // "" = not a meal to cook
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	RecipeID  string `json:"-"`
	Slug      string `json:"-"`
	Minutes   int    `json:"minutes,omitempty"`
	Servings  string `json:"-"`
	Why       string `json:"-"`
	New       bool   `json:"new,omitempty"`
	Changed   bool   `json:"-"` // a person planned or changed it
	OverLimit bool   `json:"-"`
}

type Day struct {
	Date      string   `json:"date"`
	Name      string   `json:"day"`
	Lunch     *Meal    `json:"lunch"`
	Dinner    *Meal    `json:"dinner"`
	CookAhead []string `json:"cook_ahead,omitempty"`
}

type WeekView struct {
	Start    string
	Days     []Day
	Targets  []plan.Progress
	Draft    *store.Draft
	Unparsed []string // planned recipes whose ingredients can't be added up
	Recipes  int
}

// View reads a week for the web page.
func (p *Planner) View(ctx context.Context, start string) (WeekView, error) {
	v := WeekView{Start: start}
	w, err := p.readWeek(ctx, start)
	if err != nil {
		return v, err
	}
	now, err := p.planned(ctx, w)
	if err != nil {
		return v, err
	}
	v.Recipes = len(w.recipes)
	v.Targets = plan.Check(w.settings, now)
	if d, err := p.Store.Draft(ctx, start); err == nil {
		v.Draft = &d
	} else if !errors.Is(err, store.ErrNotFound) {
		return v, err
	}
	for d := 0; d < 7; d++ {
		v.Days = append(v.Days, Day{Date: w.date(d), Name: plan.DayNames[d]})
	}
	meals := map[int]planMeal{}
	listed := map[string]bool{}
	for i, s := range plan.Slots {
		m := &Meal{Slot: s.Key, Kind: "open", Name: "Nothing planned"}
		e, taken := w.entries[i]
		if taken {
			if _, mine := w.mine(s.Key); mine {
				m.Why = w.made[s.Key].Why
			} else {
				m.Changed = true
			}
		}
		switch r := now[i]; {
		case r != nil:
			m.Kind, m.Name, m.RecipeID, m.Slug, m.Minutes, m.New = "recipe", r.Name, r.ID, r.Slug, r.Minutes, r.Suggested
			meals[i] = planMeal{r.ID, e.RecipeScale}
			limit := 0
			if s.Reheat {
				limit = w.settings.ReheatMin
			} else if s.Day >= 1 && s.Day <= 5 {
				limit = w.settings.WeeknightMin
			}
			m.OverLimit = limit > 0 && r.Minutes > limit
			m.Servings = servings(e.RecipeScale, r.Servings)
			if r.Unparsed > 0 && !listed[r.ID] {
				listed[r.ID] = true
				v.Unparsed = append(v.Unparsed, r.Name)
			}
		case taken:
			m.Kind, m.Name = "note", firstNonEmpty(e.Title, e.Text)
		}
		if s.Meal == "lunch" {
			v.Days[s.Day].Lunch = m
		} else {
			v.Days[s.Day].Dinner = m
		}
	}
	for _, e := range w.all {
		day, err := time.Parse(dateOnly, e.Date)
		if err != nil || e.Type != "lunch" {
			continue
		}
		if d := int(day.Sub(w.day).Hours() / 24); d >= 1 && d <= 5 && v.Days[d].Lunch == nil {
			m := &Meal{Kind: "note", Name: firstNonEmpty(e.Title, e.Text)}
			if e.RecipeID != "" {
				if r, err := p.recipe(ctx, w.token, e.RecipeID, ""); err == nil {
					m = &Meal{Kind: "recipe", Name: r.Name, RecipeID: r.ID, Slug: r.Slug}
				}
			}
			v.Days[d].Lunch = m
		}
	}
	for batch, d := range map[string]int{"A": 0, "B": 3} {
		if v.Days[d].CookAhead, err = p.staples(ctx, w, meals, batch); err != nil {
			return v, err
		}
	}
	return v, nil
}

func servings(scale, recipe float64) string {
	if scale <= 0 {
		scale = 1
	}
	if recipe <= 0 {
		return fmt.Sprintf("%s× the recipe", short(scale))
	}
	return fmt.Sprintf("serves %s", short(scale*recipe))
}

func short(f float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", f), "0"), ".")
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x = strings.TrimSpace(x); x != "" {
			return x
		}
	}
	return ""
}

// Choice is a recipe to put in a slot instead.
type Choice struct {
	ID, Name string
	Minutes  int
	About    string
	New      bool
	DaysAgo  int
	InWeek   bool
}

// Choices ranks every main course for one slot, the best first.
func (p *Planner) Choices(ctx context.Context, start, slot string) ([]Choice, error) {
	i := plan.SlotIndex(slot)
	if i < 0 {
		return nil, fmt.Errorf("no such meal: %q", slot)
	}
	w, err := p.readWeek(ctx, start)
	if err != nil {
		return nil, err
	}
	now, err := p.planned(ctx, w)
	if err != nil {
		return nil, err
	}
	fixed := map[int]*plan.Recipe{}
	inWeek := map[string]bool{}
	for k := range plan.Slots {
		fixed[k] = now[k]
		if now[k] != nil {
			inWeek[now[k].ID] = true
		}
	}
	blank := make(plan.Plan, len(plan.Slots))
	for k := range blank {
		blank[k] = -1
	}
	var out []Choice
	for _, r := range plan.Alternatives(plan.Problem{Recipes: w.recipes, Settings: w.settings, Fixed: fixed, Seed: start}, blank, i) {
		x := w.recipes[r]
		if now[i] != nil && now[i].ID == x.ID {
			continue
		}
		var about []string
		for _, t := range []string{x.Protein, x.Grain} {
			if t != "" {
				about = append(about, t)
			}
		}
		out = append(out, Choice{ID: x.ID, Name: x.Name, Minutes: x.Minutes, About: strings.Join(about, ", "), New: x.Suggested, DaysAgo: x.DaysAgo, InWeek: inWeek[x.ID]})
	}
	return out, nil
}

// SetMeal puts a recipe in a slot, or clears it ("" with a title such as
// "Eating out"). A person asked for this, so it may replace anything.
func (p *Planner) SetMeal(ctx context.Context, start, slot, recipeID, title string) error {
	return p.setMeals(ctx, start, []MealChange{{Slot: slot, RecipeID: recipeID, Title: title}}, false)
}

// setMeals makes several changes, or none: if one fails, those before it are
// put back. asSeen refuses if a meal is no longer what it was when the change
// was proposed.
func (p *Planner) setMeals(ctx context.Context, start string, changes []MealChange, asSeen bool) error {
	p.busy.Lock() // changes are short: wait for the one under way
	defer p.busy.Unlock()
	w, err := p.readWeek(ctx, start)
	if err != nil {
		return err
	}
	slots, entries := make([]int, len(changes)), make([]mealie.Entry, len(changes))
	for n, c := range changes {
		i := plan.SlotIndex(c.Slot)
		if i < 0 {
			return fmt.Errorf("no such meal: %q", c.Slot)
		}
		if asSeen && w.print(i) != c.Was {
			return ErrStale
		}
		s := plan.Slots[i]
		e := mealie.Entry{Date: w.date(s.Day), Type: s.Meal, Title: c.Title}
		if c.RecipeID != "" {
			r, ok := w.byID[c.RecipeID]
			if !ok {
				return errors.New("that recipe isn't in Mealie any more")
			}
			e.Title, e.RecipeID, e.RecipeScale = "", c.RecipeID, plan.Scale(s, w.settings.Servings, w.recipes[r].Servings)
		} else if strings.TrimSpace(c.Title) == "" {
			return errors.New("say what happens instead")
		}
		slots[n], entries[n] = i, e
	}
	var undo []func(context.Context) error
	for n, e := range entries {
		old, taken := w.entries[slots[n]]
		if taken {
			e.ID, e.GroupID, e.UserID = old.ID, old.GroupID, old.UserID
			e, err = p.Mealie.UpdateEntry(ctx, w.token, e)
		} else {
			e, err = p.Mealie.CreateEntry(ctx, w.token, e)
		}
		if err != nil {
			c, done := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer done()
			for _, back := range undo {
				if e := back(c); e != nil {
					p.Log.Error("putting a meal back", "err", e)
				}
			}
			return err
		}
		undo = append(undo, func(ctx context.Context) error {
			if taken {
				_, err := p.Mealie.UpdateEntry(ctx, w.token, old)
				return err
			}
			return p.Mealie.DeleteEntry(ctx, w.token, e.ID)
		})
		entries[n] = e
	}
	// From now on they're theirs: a new draft won't touch them. The old records
	// stay, so a new recipe that was swapped out is known to be refused.
	for n, e := range entries {
		for k, x := range w.all {
			if x.ID == e.ID {
				w.all = append(w.all[:k:k], w.all[k+1:]...)
				break
			}
		}
		w.all = append(w.all, e)
		w.entries[slots[n]] = e
	}

	// The notes follow: leftovers and what to cook ahead.
	want := map[string]wanted{}
	meals := map[int]planMeal{}
	for k, sl := range plan.Slots {
		if x, ok := w.entries[k]; ok && x.RecipeID != "" {
			meals[k] = planMeal{x.RecipeID, x.RecipeScale}
		}
		if x, mine := w.mine(sl.Key); mine {
			want[sl.Key] = wanted{x, w.made[sl.Key].Why, w.made[sl.Key].Requested}
		}
	}
	return p.write(ctx, w, want, meals)
}

// UpdateGroceries runs the grocery list again, as the weekly step does.
func (p *Planner) UpdateGroceries(ctx context.Context, start string) (Result, error) {
	p.busy.Lock()
	defer p.busy.Unlock()
	return p.MakeGroceries(ctx, start)
}

// FixIngredients has Mealie split the ingredient lines of a week's recipes
// into amounts and foods. It returns how many lines it could split.
func (p *Planner) FixIngredients(ctx context.Context, start string) (int, error) {
	w, err := p.readWeek(ctx, start)
	if err != nil {
		return 0, err
	}
	now, err := p.planned(ctx, w)
	if err != nil {
		return 0, err
	}
	total, done := 0, map[string]bool{}
	for _, r := range now {
		if r == nil || r.Unparsed == 0 || done[r.ID] {
			continue
		}
		done[r.ID] = true
		n, err := p.Mealie.ParseIngredients(ctx, w.token, r.Slug)
		if err != nil {
			return total, err
		}
		total += n
		p.cacheMu.Lock()
		delete(p.cache, r.ID)
		p.cacheMu.Unlock()
	}
	return total, nil
}

// AddRequest puts a wish on the shared list.
func (p *Planner) AddRequest(ctx context.Context, text string) error {
	token, proj, err := p.project(ctx, p.RequestsProject)
	if err != nil {
		return err
	}
	_, err = p.Vikunja.CreateTaskFields(ctx, token, proj.ID, map[string]any{"title": text})
	return err
}

// Today is what another system may show: names of meals, nothing else.
type Today struct {
	Dinner    string   `json:"dinner"`
	Lunch     string   `json:"lunch"`
	Tomorrow  string   `json:"tomorrow_dinner"`
	Minutes   int      `json:"dinner_minutes"`
	CookAhead []string `json:"cook_ahead"`
	Groceries int      `json:"groceries_open"`
	Week      []Day    `json:"week"`
	NextReady bool     `json:"next_week_planned"`
}

func (p *Planner) Today(ctx context.Context, now time.Time) (Today, error) {
	t := Today{Dinner: "Nothing planned", Lunch: "Nothing planned", Tomorrow: "Nothing planned", CookAhead: []string{}}
	this, next := schedule.ThisWeek(now), schedule.Week(now)
	v, err := p.View(ctx, this)
	if err != nil {
		return t, err
	}
	t.Week = v.Days
	name := func(m *Meal) string {
		if m == nil {
			return "Nothing planned"
		}
		return m.Name
	}
	d := v.Days[int(now.Weekday())]
	t.Dinner, t.Lunch = name(d.Dinner), name(d.Lunch)
	if d.Dinner != nil {
		t.Minutes = d.Dinner.Minutes
	}
	if d.CookAhead != nil {
		t.CookAhead = d.CookAhead
	}
	n, err := p.View(ctx, next)
	if err != nil {
		return t, err
	}
	for _, x := range n.Days {
		t.NextReady = t.NextReady || (x.Dinner != nil && x.Dinner.Kind == "recipe")
	}
	if now.Weekday() == time.Saturday {
		t.Tomorrow = name(n.Days[0].Dinner)
	} else {
		t.Tomorrow = name(v.Days[int(now.Weekday())+1].Dinner)
	}
	if token, proj, err := p.project(ctx, p.GroceriesProject); err == nil {
		if open, err := p.Vikunja.OpenTasks(ctx, token, proj.ID); err == nil {
			t.Groceries = len(open)
		}
	}
	return t, nil
}
