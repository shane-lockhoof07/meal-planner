package planner

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
	"meal-planner/internal/schedule"
	"meal-planner/internal/store"
)

// Meal is one line of the week, for people to read.
type Meal struct {
	Slot      string     `json:"-"` // "" = not a meal to cook
	Date      string     `json:"-"`
	Meal      string     `json:"-"` // lunch | dinner
	Kind      string     `json:"kind"`
	Name      string     `json:"name"`
	RecipeID  string     `json:"-"`
	Slug      string     `json:"-"`
	Minutes   int        `json:"minutes,omitempty"`
	Servings  string     `json:"-"`
	Why       string     `json:"-"`
	New       bool       `json:"new,omitempty"`
	Changed   bool       `json:"-"` // a person planned or changed it
	OverLimit bool       `json:"-"`
	Warn      []string   `json:"warnings,omitempty"` // it has something that is kept out
	Rather    []string   `json:"-"`                  // what it has that they'd rather avoid
	Versions  []Offered  `json:"-"`                  // waiting for an answer
	Ahead     []PrepTask `json:"-"`                  // what to start before the cooking
}

// Offered is a version of a meal's recipe to look at.
type Offered struct {
	ID   int64
	Kind string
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
	ToBuy    int    // different foods on the grocery list, about
	Offered  int    // versions of recipes to look at
	ShopBy   string // "Sat 4:10 PM", when something has to be started before the week begins
}

// View reads a week for the web page.
func (p *Planner) View(ctx context.Context, start string) (WeekView, error) {
	w, err := p.readWeek(ctx, start)
	if err != nil {
		return WeekView{Start: start}, err
	}
	return p.view(ctx, w)
}

func (p *Planner) view(ctx context.Context, w *week) (WeekView, error) {
	start := w.start
	v := WeekView{Start: start}
	var ids []string
	for i, e := range w.entries {
		if _, main := w.byID[e.RecipeID]; !main || plan.Slots[i].Batch != "" {
			ids = append(ids, e.RecipeID)
		}
	}
	p.readFresh(ctx, w.household, ids)
	now, err := p.planned(ctx, w)
	if err != nil {
		return v, err
	}
	v.Recipes = len(w.recipes)
	v.Targets, v.ToBuy = plan.Check(w.settings, now), plan.ToBuy(now)
	if d, err := p.Store.Draft(ctx, start); err == nil {
		v.Draft = &d
	} else if !errors.Is(err, store.ErrNotFound) {
		return v, err
	}
	for d := 0; d < 7; d++ {
		v.Days = append(v.Days, Day{Date: w.date(d), Name: plan.DayNames[d]})
	}
	all, err := p.Store.Versions(ctx)
	if err != nil {
		return v, err
	}
	offered := map[string][]Offered{}
	for _, x := range all {
		if x.State == "offered" && x.Week == start {
			offered[x.RecipeID] = append(offered[x.RecipeID], Offered{x.ID, x.Kind})
		}
	}
	meals := map[int]planMeal{}
	tasks := w.tasks(now, time.Local)
	if t := shopBefore(tasks, start); t != nil {
		v.ShopBy = t.When()
	}
	listed := map[string]bool{}
	for i, s := range plan.Slots {
		m := &Meal{Slot: s.Key, Date: w.date(s.Day), Meal: s.Meal, Kind: "open", Name: "Nothing planned"}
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
			m.Warn, m.Rather = r.Kept.Warnings(), r.Kept.Rather()
			meals[i] = planMeal{r.ID, e.RecipeScale}
			m.Versions = offered[r.ID]
			for _, t := range tasks {
				if strings.HasPrefix(t.Key, s.Key+":") {
					m.Ahead = append(m.Ahead, t)
				}
			}
			v.Offered += len(m.Versions)
			delete(offered, r.ID) // once, if the recipe comes twice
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
				if r, err := p.freshRecipe(ctx, w.household, e.RecipeID); err == nil {
					m = &Meal{Kind: "recipe", Name: r.Name, RecipeID: r.ID, Slug: r.Slug, Warn: p.kept(ctx, w.token, w.settings, r).Warnings()}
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
	Disliked bool
	Ahead    string // "Sat 4:10 PM", when it has to be started ahead
	KeptOut  string // why the planner wouldn't plan it
	Rather   []string
}

// Choices ranks every main course for one slot, the best first, and says what
// is planned there now (nil = nothing to cook).
func (p *Planner) Choices(ctx context.Context, start, slot string) ([]Choice, *plan.Recipe, error) {
	i := plan.SlotIndex(slot)
	if i < 0 {
		return nil, nil, fmt.Errorf("no such meal: %q", slot)
	}
	w, err := p.readWeek(ctx, start)
	if err != nil {
		return nil, nil, err
	}
	now, err := p.planned(ctx, w)
	if err != nil {
		return nil, nil, err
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
		ahead := ""
		if at := x.PrepStarts(w.settings, plan.Slots[i]); len(at) > 0 {
			ahead = plan.LocalTime(w.day, at[0], time.Local).Format("Mon 3:04 PM")
		}
		out = append(out, Choice{Ahead: ahead, ID: x.ID, Name: x.Name, Minutes: x.Minutes, About: strings.Join(about, ", "), New: x.Suggested, DaysAgo: x.DaysAgo, InWeek: inWeek[x.ID], Disliked: x.Taste.Disliked,
			KeptOut: x.Kept.Out(), Rather: x.Kept.Rather()})
	}
	return out, now[i], nil
}

// SetMeal puts a recipe in a slot, or clears it ("" with a title such as
// "Eating out"). A person asked for this, so it may replace anything.
func (p *Planner) SetMeal(ctx context.Context, start, slot, recipeID, title string) error {
	return p.setMeals(ctx, start, []MealChange{{Slot: slot, RecipeID: recipeID, Title: title}}, nil)
}

// setMeals makes several changes, or none: if anything fails, what was written
// is put back. With the proposal they come from, it refuses if the week has
// changed so that they no longer fit.
func (p *Planner) setMeals(ctx context.Context, start string, changes []MealChange, from *Proposal) error {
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
		if from != nil && w.print(i) != c.Was {
			return ErrStale
		}
		slots[n] = i
	}
	var now, after []*plan.Recipe
	moves := map[int]int{}
	if from != nil {
		if now, err = p.planned(ctx, w); err != nil {
			return err
		}
		after, moves = append(after, now...), moved(now, slots, changes)
	}
	for n, c := range changes {
		s := plan.Slots[slots[n]]
		e := mealie.Entry{Date: w.date(s.Day), Type: s.Meal, Title: c.Title}
		var r *plan.Recipe
		if c.RecipeID != "" {
			j, trades := moves[n]
			if k, ok := w.byID[c.RecipeID]; ok {
				r = &w.recipes[k]
			} else if trades {
				r = now[j] // not a main course, but they planned it
			} else {
				return errors.New("that recipe isn't in Mealie any more")
			}
			e.Title, e.RecipeID, e.RecipeScale = "", c.RecipeID, r.Scale(s, w.settings.Servings)
			if c.Scale > 0 {
				e.RecipeScale = c.Scale
			}
			if trades {
				// A meal that moves takes along what somebody set on it. The
				// planner's own amount is worked out again for the new day.
				old := w.entries[j]
				e.Title, e.Text = old.Title, old.Text
				if _, mine := w.mine(plan.Slots[j].Key); !mine && old.RecipeScale > 0 {
					e.RecipeScale = old.RecipeScale
				}
			}
		} else if strings.TrimSpace(c.Title) == "" {
			return errors.New("say what happens instead")
		}
		entries[n] = e
		if from != nil {
			after[slots[n]] = r
		}
	}
	if from != nil {
		// Another meal may have changed since, and the rules look at them all.
		for _, x := range plan.Breaks(w.settings, now, after) {
			if !slices.Contains(from.Broken, x) {
				return ErrStale
			}
		}
	}
	for n, e := range entries {
		if old, taken := w.entries[slots[n]]; taken {
			e.ID, e.GroupID, e.UserID = old.ID, old.GroupID, old.UserID
			e, err = p.updateEntry(ctx, w, old, e)
		} else {
			e, err = p.createEntry(ctx, w, e)
		}
		if err != nil {
			return p.putBack(ctx, w, err)
		}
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
	if err := p.write(ctx, w, want, meals); err != nil {
		return p.putBack(ctx, w, err)
	}
	return nil
}

// moved finds the changes that bring a recipe from another meal that changes
// too: which change, and the slot it comes from.
func moved(now []*plan.Recipe, slots []int, changes []MealChange) map[int]int {
	out, taken := map[int]int{}, map[int]bool{}
	for n, c := range changes {
		for m, j := range slots {
			if c.RecipeID != "" && m != n && !taken[j] && now[j] != nil && now[j].ID == c.RecipeID && changes[m].RecipeID != c.RecipeID {
				out[n], taken[j] = j, true
				break
			}
		}
	}
	return out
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
	Dinner    string    `json:"dinner"`
	Lunch     string    `json:"lunch"`
	Tomorrow  string    `json:"tomorrow_dinner"`
	Minutes   int       `json:"dinner_minutes"`
	CookAhead []string  `json:"cook_ahead"`
	Groceries int       `json:"groceries_open"`
	Week      []Day     `json:"week"`
	NextReady bool      `json:"next_week_planned"`
	Prep      []ToStart `json:"prep"` // in the next two days
}

// ToStart is something to do ahead of a meal.
type ToStart struct {
	What string    `json:"what"`
	At   time.Time `json:"at"`
	Meal string    `json:"meal"`
	Dish string    `json:"dish"`
}

func (p *Planner) Today(ctx context.Context, now time.Time) (Today, error) {
	t := Today{Dinner: "Nothing planned", Lunch: "Nothing planned", Tomorrow: "Nothing planned", CookAhead: []string{}, Prep: []ToStart{}}
	weeks, err := p.readWeeks(ctx, schedule.ThisWeek(now), schedule.Week(now))
	if err != nil {
		return t, err
	}
	v, err := p.view(ctx, weeks[0])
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
	n, err := p.view(ctx, weeks[1])
	if err != nil {
		return t, err
	}
	for _, day := range slices.Concat(v.Days, n.Days) {
		for _, m := range []*Meal{day.Lunch, day.Dinner} {
			if m == nil {
				continue
			}
			for _, x := range m.Ahead {
				if x.Start.After(now.Add(-prepLate)) && x.Start.Before(now.Add(48*time.Hour)) {
					t.Prep = append(t.Prep, ToStart{x.What, x.Start, x.Meal, x.Dish})
				}
			}
		}
	}
	slices.SortStableFunc(t.Prep, func(a, b ToStart) int { return a.At.Compare(b.At) })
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
