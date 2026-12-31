package planner

import (
	"context"
	"errors"
	"fmt"
	"html"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"meal-planner/internal/grocery"
	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
	"meal-planner/internal/schedule"
	"meal-planner/internal/store"
	"meal-planner/internal/vikunja"
)

const (
	draftWindow = 13 * time.Hour // from Thursday 23:00 to Friday noon
	modelWait   = 6 * time.Hour  // until 05:00; after that the rules decide alone
	lookBack    = 28             // days in which a recipe counts as recent
)

// ErrBusy: a draft, a swap or a grocery run is under way.
var ErrBusy = errors.New("the planner is busy with this week; try again in a minute")

// draft makes the plan when it's due, once a week.
func (p *Planner) draft(ctx context.Context, now time.Time) error {
	at, due := p.DraftAt.Due(now, draftWindow)
	if !due || now.Before(p.draftNext) {
		return nil
	}
	if on, err := p.connected(ctx, "mealie"); err != nil || !on {
		return err
	}
	week := schedule.Week(at)
	if _, done, err := p.Store.Run(ctx, "plan", week); err != nil || done {
		return err
	}
	wait := at.Add(modelWait).Sub(now)
	d, err := p.MakePlan(ctx, week, wait, false)
	if err != nil {
		p.draftNext = now.Add(retryAfter)
		return fmt.Errorf("plan: %w", err)
	}
	return p.Store.FinishRun(ctx, "plan", week, d.Meals)
}

func (p *Planner) draftNotice(ctx context.Context, now time.Time) error {
	at, due := p.DraftNoticeAt.Due(now, noticeWindow)
	if !due {
		return nil
	}
	if on, err := p.connected(ctx, "mealie"); err != nil || !on {
		return err
	}
	week := schedule.Week(at)
	meals, done, err := p.Store.Run(ctx, "plan", week)
	if err != nil {
		return err
	}
	if !done {
		return p.notifyAll(ctx, "plan-failed", week, "Next week's plan isn't ready",
			"Something went wrong overnight. It keeps trying until noon.", p.WebLink)
	}
	if meals == 0 {
		return p.notifyAll(ctx, "plan", week, "No plan for next week", "There were no recipes to plan with.", p.WebLink)
	}
	msg := fmt.Sprintf("%d meals to look over. Change what you like today; the groceries are listed tonight.", meals)
	if d, err := p.Store.Draft(ctx, week); err == nil && !d.ByModel {
		msg += " The model wasn't available, so it's a simpler plan."
	}
	if n, _, err := p.Store.Run(ctx, "versions", week); err == nil && n > 0 {
		msg += fmt.Sprintf(" %d simpler or premade versions to look at.", n)
	}
	return p.notifyAll(ctx, "plan", week, "Next week's plan is ready", msg, p.WebLink)
}

// library reads every recipe with its ingredients. Details are kept in
// memory until Mealie says the recipe changed. The lists and maps in them are
// shared: replace one, never change it.
func (p *Planner) library(ctx context.Context, token string, st plan.Settings, ahead preps) ([]plan.Recipe, error) {
	all, err := p.Mealie.Recipes(ctx, token)
	if err != nil {
		return nil, err
	}
	found, err := p.Store.Suggestions(ctx)
	if err != nil {
		return nil, err
	}
	state := map[string]string{}
	for _, s := range found {
		if s.RecipeID != "" {
			state[s.RecipeID] = s.State
		}
	}
	// Taking the tag off in Mealie gives a refused recipe another chance.
	all = slices.DeleteFunc(all, func(r mealie.Recipe) bool { return state[r.ID] == "rejected" && tagged(r) })
	if err := p.readAhead(ctx, token, all); err != nil {
		return nil, err
	}
	never := st.Never()
	var out []plan.Recipe
	for _, r := range all {
		d, err := p.described(ctx, token, r.ID, r.UpdatedAt, never)
		if errors.Is(err, mealie.ErrNotFound) {
			continue // deleted just now
		}
		if err != nil {
			return nil, err
		}
		ahead.better(&d, r.UpdatedAt)
		d.Suggested = state[r.ID] == "offered"
		out = append(out, d)
	}
	p.keepOut(st, out)
	return out, nil
}

// describe is a recipe for the rules, with what it adds to the grocery list.
func describe(r mealie.Recipe, never []string) plan.Recipe {
	d := plan.Describe(r)
	d.Buys = grocery.Buys(r, never...)
	return d
}

func tagged(r mealie.Recipe) bool {
	for _, t := range r.Tags {
		if strings.EqualFold(t.Name, trialTag) {
			return true
		}
	}
	return false
}

// cached is a recipe as it was read, and what the rules made of it: that is
// much more work than reading it. A new reading replaces both.
type cached struct {
	updated string
	recipe  *mealie.Recipe
	rules   *plan.Recipe // nil = not worked out yet
	never   string       // the foods never bought that rules goes by
}

// inMemory finds a recipe that is still the one of updated.
func (p *Planner) inMemory(id, updated string) (cached, bool) {
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()
	c, ok := p.cache[id]
	return c, ok && updated != "" && c.updated == updated
}

// recipe reads a recipe: from memory if it is still the one of updated, and
// from Mealie with "". What shows people ingredients always asks Mealie: a food
// that gets another name there changes the recipe, but not when it was updated.
func (p *Planner) recipe(ctx context.Context, token, id, updated string) (mealie.Recipe, error) {
	if c, ok := p.inMemory(id, updated); ok {
		return *c.recipe, nil
	}
	r, err := p.Mealie.Recipe(ctx, token, id)
	if err != nil {
		return r, err
	}
	if updated == "" {
		updated = r.UpdatedAt
	}
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()
	if p.cache == nil {
		p.cache = map[string]cached{}
	}
	p.cache[id] = cached{updated: updated, recipe: &r}
	return r, nil
}

// described is a recipe for the rules. That takes much more work than reading
// it, so it's done once for each reading.
func (p *Planner) described(ctx context.Context, token, id, updated string, never []string) (plan.Recipe, error) {
	key := strings.Join(never, ",")
	c, ok := p.inMemory(id, updated)
	if ok && c.rules != nil && c.never == key {
		return *c.rules, nil
	}
	if !ok {
		r, err := p.recipe(ctx, token, id, updated)
		if err != nil {
			return plan.Recipe{}, err
		}
		if c, ok = p.inMemory(id, updated); !ok {
			return describe(r, never), nil
		}
	}
	d := describe(*c.recipe, never)
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()
	if p.cache[id].recipe == c.recipe { // or somebody has read it again
		c.rules, c.never = &d, key
		p.cache[id] = c
	}
	return d, nil
}

// readAhead reads the recipes that aren't in memory yet. After a start that is
// all of them, and one by one takes longer than anybody waits.
func (p *Planner) readAhead(ctx context.Context, token string, all []mealie.Recipe) error {
	missing := func() (out []mealie.Recipe) {
		for _, r := range all {
			if _, ok := p.inMemory(r.ID, r.UpdatedAt); !ok && r.UpdatedAt != "" {
				out = append(out, r)
			}
		}
		return out
	}
	if len(missing()) == 0 {
		return nil
	}
	p.fillMu.Lock() // whoever comes second finds what the first one read
	defer p.fillMu.Unlock()
	return sideBySide(ctx, missing(), func(ctx context.Context, r mealie.Recipe) error {
		_, err := p.recipe(ctx, token, r.ID, r.UpdatedAt)
		return unlessGone(err)
	})
}

// atOnce is how many recipes are read from Mealie side by side.
const atOnce = 4

// sideBySide does something for each, a few at once. The first failure stops
// the rest.
func sideBySide[T any](ctx context.Context, list []T, do func(context.Context, T) error) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	todo := make(chan T)
	var wg sync.WaitGroup
	for range min(atOnce, len(list)) {
		wg.Go(func() {
			for x := range todo {
				if ctx.Err() == nil {
					if err := do(ctx, x); err != nil {
						stop(err)
					}
				}
			}
		})
	}
	for _, x := range list {
		todo <- x
	}
	close(todo)
	wg.Wait()
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return nil
}

// week is a week as it is in Mealie, with everything needed to change it.
type week struct {
	*household
	start   string
	day     time.Time
	recipes []plan.Recipe // every main course
	byID    map[string]int
	entries map[int]mealie.Entry // by slot
	lunches map[int]bool         // days with something for lunch already
	all     []mealie.Entry
	before  []mealie.Entry // of the last weeks
	made    map[string]store.PlanEntry
	undo    []func(context.Context) error // see putBack
}

// household is what every week goes by. It's read once for all the weeks that
// one request looks at.
type household struct {
	token    string
	settings plan.Settings
	copies   map[string]string // recipes made from a version: what they're of
	ahead    preps
	said     []store.Feedback      // about meals, the oldest first
	taste    map[string]plan.Taste // by recipe, from that
	library  []plan.Recipe
	fresh    map[string]mealie.Recipe // read from Mealie for this request; see readFresh
}

func (p *Planner) readHousehold(ctx context.Context) (*household, error) {
	if p.Mealie == nil {
		return nil, errors.New("MEALS_MEALIE_URL is not set")
	}
	h := &household{fresh: map[string]mealie.Recipe{}}
	var err error
	if h.token, err = p.token(ctx, "mealie"); err != nil {
		return nil, err
	}
	if h.settings, err = p.Settings(ctx); err != nil {
		return nil, err
	}
	if h.copies, err = p.Store.RecipeCopies(ctx); err != nil {
		return nil, err
	}
	if h.ahead, err = p.Store.RecipePreps(ctx); err != nil {
		return nil, err
	}
	if h.said, err = p.Store.Feedback(ctx); err != nil {
		return nil, err
	}
	h.taste = tastes(h.said)
	h.library, err = p.library(ctx, h.token, h.settings, h.ahead)
	return h, err
}

// readFresh asks Mealie for the recipes that freshRecipe is about to be asked
// for, a few at once. One that fails is left out: freshRecipe says why.
func (p *Planner) readFresh(ctx context.Context, h *household, ids []string) {
	var todo []string
	for _, id := range ids {
		if _, ok := h.fresh[id]; !ok && id != "" && !slices.Contains(todo, id) {
			todo = append(todo, id)
		}
	}
	var mu sync.Mutex
	_ = sideBySide(ctx, todo, func(ctx context.Context, id string) error {
		r, err := p.recipe(ctx, h.token, id, "")
		if err == nil {
			mu.Lock()
			h.fresh[id] = r
			mu.Unlock()
		}
		return unlessGone(err)
	})
}

// freshRecipe is a recipe as it is in Mealie: asked for once in a request.
func (p *Planner) freshRecipe(ctx context.Context, h *household, id string) (mealie.Recipe, error) {
	if r, ok := h.fresh[id]; ok {
		return r, nil
	}
	r, err := p.recipe(ctx, h.token, id, "")
	if err == nil {
		h.fresh[id] = r
	}
	return r, err
}

// mine reports whether the planner made this entry and nobody changed it.
func (w *week) mine(slot string) (mealie.Entry, bool) {
	m, ok := w.made[slot]
	if !ok {
		return mealie.Entry{}, false
	}
	for _, e := range w.all {
		if e.ID == m.EntryID {
			return e, entryPrint(e) == m.Written
		}
	}
	return mealie.Entry{}, false
}

func (w *week) date(day int) string { return w.day.AddDate(0, 0, day).Format(dateOnly) }

func entryPrint(e mealie.Entry) string {
	scale := e.RecipeScale
	if scale <= 0 {
		scale = 1
	}
	return fingerprint(fmt.Sprintf("%s %s %s %.3f %s", e.Date, e.Type, e.RecipeID, scale, e.Title), e.Text)
}

func (p *Planner) readWeek(ctx context.Context, start string) (*week, error) {
	ws, err := p.readWeeks(ctx, start)
	if err != nil {
		return nil, err
	}
	return ws[0], nil
}

func (p *Planner) readWeeks(ctx context.Context, starts ...string) ([]*week, error) {
	var h *household
	var out []*week
	for _, start := range starts {
		w, err := p.weekEntries(ctx, start, &h)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, nil
}

// weekEntries reads a week, and the household when nobody has yet.
func (p *Planner) weekEntries(ctx context.Context, start string, h **household) (*week, error) {
	day, err := time.Parse(dateOnly, start)
	if err != nil {
		return nil, err
	}
	if day.Weekday() != time.Sunday {
		return nil, fmt.Errorf("%s is not a Sunday", start)
	}
	if *h == nil {
		if *h, err = p.readHousehold(ctx); err != nil {
			return nil, err
		}
	}
	w := &week{household: *h, start: start, day: day, byID: map[string]int{}, entries: map[int]mealie.Entry{}, lunches: map[int]bool{}}
	if w.made, err = p.Store.PlanEntries(ctx, start); err != nil {
		return nil, err
	}
	if w.all, err = p.Mealie.Plan(ctx, w.token, start, w.date(6)); err != nil {
		return nil, err
	}
	for _, e := range w.all {
		d, err := time.Parse(dateOnly, e.Date)
		if err != nil || e.EndDate != "" {
			continue
		}
		n := int(d.Sub(day).Hours() / 24)
		if e.Type == "lunch" {
			w.lunches[n] = true
		}
		for i, s := range plan.Slots {
			if s.Day != n || s.Meal != e.Type {
				continue
			}
			// With several entries for a meal, the one with a recipe counts.
			if old, taken := w.entries[i]; !taken || (old.RecipeID == "" && e.RecipeID != "") {
				w.entries[i] = e
			}
		}
	}
	if w.before, err = p.Mealie.Plan(ctx, w.token, w.date(-lookBack), w.date(-1)); err != nil {
		return nil, err
	}
	ago := map[string]int{} // by dish: a version counts as its recipe
	for _, e := range w.before {
		if d, err := time.Parse(dateOnly, e.Date); err == nil && e.RecipeID != "" {
			n := int(day.Sub(d).Hours() / 24)
			dish := firstNonEmpty(w.copies[e.RecipeID], e.RecipeID)
			if old, ok := ago[dish]; !ok || n < old {
				ago[dish] = n
			}
		}
	}
	for _, r := range w.library {
		if r.IsMain() {
			r.Of, r.Taste = w.copies[r.ID], w.taste[r.ID]
			r.DaysAgo = ago[r.Dish()]
			w.byID[r.ID] = len(w.recipes)
			w.recipes = append(w.recipes, r)
		}
	}
	return w, nil
}

// planned is the recipe in each slot, for the rules.
func (p *Planner) planned(ctx context.Context, w *week) ([]*plan.Recipe, error) {
	out := make([]*plan.Recipe, len(plan.Slots))
	for i, e := range w.entries {
		if e.RecipeID == "" {
			continue
		}
		if r, ok := w.byID[e.RecipeID]; ok {
			out[i] = &w.recipes[r]
			continue
		}
		full, err := p.freshRecipe(ctx, w.household, e.RecipeID)
		if err != nil {
			return nil, err
		}
		d := describe(full, w.settings.Never())
		w.ahead.better(&d, full.UpdatedAt)
		d.Of, d.Taste = w.copies[d.ID], w.taste[d.ID]
		d.Kept = p.kept(ctx, w.token, w.settings, full)
		out[i] = &d
	}
	return out, nil
}

// problem is the week as the solver wants it. What people put there or
// changed stays, and so does what was asked for, unless that has something that
// is kept out by now.
func (p *Planner) problem(ctx context.Context, start string) (*week, plan.Problem, error) {
	var prob plan.Problem
	w, err := p.readWeek(ctx, start)
	if err != nil {
		return nil, prob, err
	}
	now, err := p.planned(ctx, w)
	if err != nil {
		return nil, prob, err
	}
	prob = plan.Problem{Recipes: w.recipes, Settings: w.settings, Fixed: map[int]*plan.Recipe{}, Locked: map[int]int{}, Seed: start}
	for i, s := range plan.Slots {
		if _, taken := w.entries[i]; !taken {
			continue
		}
		if _, mine := w.mine(s.Key); !mine || w.made[s.Key].Requested && (now[i] == nil || now[i].Kept.Out() == "") {
			prob.Fixed[i] = now[i]
		}
	}
	return w, prob, nil
}

// MakePlan drafts a week into Mealie, replacing the planner's own earlier
// draft. It waits up to modelWait for the model, then plans by the rules
// alone. interactive: someone is waiting for it.
func (p *Planner) MakePlan(ctx context.Context, start string, modelWait time.Duration, interactive bool) (store.Draft, error) {
	var d store.Draft
	if !p.drafting.TryLock() {
		return d, ErrBusy
	}
	defer p.drafting.Unlock()

	if !interactive {
		// New recipes first, so they can be in this plan. Never a reason to fail.
		if err := p.suggest(ctx, start); err != nil {
			p.Log.Warn("looking for new recipes", "err", err)
		}
	}
	w, prob, err := p.problem(ctx, start)
	if err != nil {
		return d, err
	}
	// Requests are read and answered as well as possible; Vikunja being down
	// doesn't stop the plan.
	_, reqs, err := p.Requests(ctx)
	if err != nil {
		p.Log.Warn("planning without the requests", "err", err)
	}
	if len(reqs) > 30 {
		reqs = reqs[:30]
	}
	wishes := make([]plan.Wish, len(reqs))
	for i, r := range reqs {
		wishes[i] = plan.Understand(r.Title+" "+plain(r.Description), w.recipes)
	}
	ans := answer{picks: map[int]int{}, why: map[int]string{}, wishes: wishes}
	hub, err := p.hub(ctx)
	if err != nil {
		return d, err
	}
	if hub != nil && len(w.recipes) > 0 {
		got, err := p.ask(ctx, hub, prob, wishes, reqs, modelWait, interactive)
		switch {
		case ctx.Err() != nil:
			return d, ctx.Err()
		case err != nil:
			p.Log.Warn("planning without the model", "err", err)
			d.Remark = "The model wasn't available."
		default:
			d.ByModel, ans = true, got
		}
	}

	p.busy.Lock()
	defer p.busy.Unlock()
	if hub != nil {
		// That may have taken hours: look again at what people did meanwhile.
		old := w.recipes
		if w, prob, err = p.problem(ctx, start); err != nil {
			return d, err
		}
		ans.follow(old, w.byID)
	}
	prob.Picks = ans.picks
	got := settle(&prob, ans.wishes)
	a := plan.Solve(prob)
	if err := p.writePlan(ctx, w, prob, a, ans, got); err != nil {
		return d, err
	}
	for i := range plan.Slots {
		if a[i] >= 0 || prob.Fixed[i] != nil {
			d.Meals++
		}
	}
	p.answer(ctx, start, reqs, ans.wishes, got, w.recipes)
	p.Log.Info("plan made", "week", start, "meals", d.Meals, "by_model", d.ByModel, "recipes", len(w.recipes), "requests", len(reqs))
	d.MadeAt = time.Now()
	return d, p.Store.SaveDraft(ctx, start, d)
}

// follow moves the answer to a newer reading of the recipes.
func (a *answer) follow(old []plan.Recipe, now map[string]int) {
	for i, r := range a.picks {
		if n, ok := now[old[r].ID]; ok {
			a.picks[i] = n
		} else {
			delete(a.picks, i)
			delete(a.why, i)
		}
	}
	for i, w := range a.wishes {
		if w.Recipe < 0 {
			continue
		}
		n, ok := now[old[w.Recipe].ID]
		if !ok {
			n, a.wishes[i].Reason = -1, "That recipe isn't in Mealie any more."
		}
		a.wishes[i].Recipe = n
	}
}

// settle gives the requests their places before anything else is planned. It
// returns the slot each request got, -1 for none.
func settle(prob *plan.Problem, wishes []plan.Wish) []int {
	got := make([]int, len(wishes))
	for n := range wishes {
		// The recipe or the settings may have changed while the model thought.
		if w := &wishes[n]; !w.Skip && w.Recipe >= 0 && prob.Recipes[w.Recipe].Kept.Out() != "" {
			w.Reason, w.Kept, w.Recipe = plan.NotPlanned(prob.Recipes[w.Recipe]), true, -1
		}
	}
	free := func(i int) bool {
		_, fixed := prob.Fixed[i]
		_, locked := prob.Locked[i]
		return !fixed && !locked
	}
	for n := range wishes {
		got[n] = -1
		if w := &wishes[n]; w.Skip && w.Slot >= 0 {
			if free(w.Slot) {
				prob.Fixed[w.Slot] = nil
				got[n] = w.Slot
			} else if r, fixed := prob.Fixed[w.Slot]; fixed && r == nil {
				got[n] = w.Slot
			} else {
				w.Reason = "There was already something planned then."
			}
		}
	}
	for pass := 0; pass < 2; pass++ { // those that name a day first
		for n := range wishes {
			w := &wishes[n]
			if w.Skip || w.Recipe < 0 || got[n] >= 0 || (w.Slot < 0) != (pass == 1) {
				continue
			}
			if w.Slot >= 0 {
				if free(w.Slot) {
					prob.Locked[w.Slot] = w.Recipe
					got[n] = w.Slot
				} else {
					w.Reason = "That meal was already taken."
				}
				continue
			}
			for i, r := range prob.Locked { // two requests, one recipe
				if r == w.Recipe {
					got[n] = i
				}
			}
			if got[n] >= 0 {
				continue
			}
			// Where it fits best by the rules, at the model's choice of day
			// when it has one.
			best := -1
			for i, r := range prob.Picks {
				if r == w.Recipe && free(i) {
					best = i
				}
			}
			if best < 0 {
				limit := func(i int) int {
					s := plan.Slots[i]
					over := 0
					switch {
					case s.Reheat:
						over = prob.Recipes[w.Recipe].Minutes - prob.Settings.ReheatMin
					case s.Day >= 1 && s.Day <= 5:
						over = prob.Recipes[w.Recipe].Minutes - prob.Settings.WeeknightMin
					case s.Meal == "lunch":
						over = 1
					}
					return max(over, 0)
				}
				for i := range plan.Slots {
					if free(i) && (best < 0 || limit(i) < limit(best)) {
						best = i
					}
				}
			}
			if best < 0 {
				w.Reason = "The week was already full."
				continue
			}
			prob.Locked[best] = w.Recipe
			got[n] = best
		}
	}
	return got
}

// wanted is an entry as the planner would have it.
type wanted struct {
	mealie.Entry
	why       string
	requested bool
}

// writePlan replaces the planner's own entries by the new ones.
func (p *Planner) writePlan(ctx context.Context, w *week, prob plan.Problem, a plan.Plan, ans answer, got []int) error {
	asked := map[int]bool{}
	for _, i := range got {
		if i >= 0 {
			asked[i] = true
		}
	}
	want := map[string]wanted{}
	meals := map[int]planMeal{}
	for i, s := range plan.Slots {
		e, taken := w.entries[i]
		_, fixed := prob.Fixed[i]
		switch {
		case a[i] >= 0:
			r := w.recipes[a[i]]
			x := wanted{Entry: mealie.Entry{Date: w.date(s.Day), Type: s.Meal, RecipeID: r.ID, RecipeScale: r.Scale(s, w.settings.Servings)}, requested: asked[i]}
			if asked[i] {
				x.why = "Someone asked for it."
			} else if n, ok := ans.picks[i]; ok && n == a[i] {
				x.why = ans.why[i]
			}
			want[s.Key] = x
			meals[i] = planMeal{r.ID, x.RecipeScale}
		case fixed && taken:
			if _, mine := w.mine(s.Key); mine { // asked for in an earlier draft
				want[s.Key] = wanted{e, w.made[s.Key].Why, true}
			}
			if e.RecipeID != "" {
				meals[i] = planMeal{e.RecipeID, e.RecipeScale}
			}
		case fixed && asked[i]:
			want[s.Key] = wanted{mealie.Entry{Date: w.date(s.Day), Type: s.Meal, Title: "No cooking", Text: "Someone asked for it."}, "Someone asked for it.", true}
		}
	}
	return p.write(ctx, w, want, meals)
}

type planMeal struct {
	recipeID string
	scale    float64
}

// write makes the planner's entries match want, adding the notes that follow
// from the meals: leftovers for lunch, and what to cook ahead.
func (p *Planner) write(ctx context.Context, w *week, want map[string]wanted, meals map[int]planMeal) error {
	for i, s := range plan.Slots {
		if _, cooked := meals[i]; !cooked || !s.Leftovers {
			continue
		}
		key := leftoversKey(s)
		_, mine := w.mine(key)
		if w.lunches[s.Day+1] && !mine {
			continue // someone has other ideas for that lunch
		}
		want[key] = wanted{Entry: mealie.Entry{Date: w.date(s.Day + 1), Type: "lunch", Title: "Leftovers", Text: "From " + plan.DayNames[s.Day] + "'s dinner."}}
	}
	for batch, day := range map[string]int{"A": 0, "B": 3} {
		staples, err := p.staples(ctx, w, meals, batch)
		if err != nil {
			return err
		}
		if len(staples) > 0 {
			want[batchKey(batch)] = wanted{Entry: mealie.Entry{Date: w.date(day), Type: "side", Title: "Cook ahead", Text: strings.Join(staples, "; ")}}
		}
	}
	keys := make([]string, 0, len(want))
	for k := range want {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		e := want[k].Entry
		old, mine := w.mine(k)
		switch {
		case mine && entryPrint(old) == entryPrint(e):
			e = old
		case mine:
			e.ID, e.GroupID, e.UserID = old.ID, old.GroupID, old.UserID
			got, err := p.updateEntry(ctx, w, old, e)
			if err != nil {
				return err
			}
			e = got
		default:
			if _, had := w.made[k]; had && !strings.HasSuffix(k, "lunch") && !strings.HasSuffix(k, "dinner") {
				continue // a note someone changed or removed
			}
			got, err := p.createEntry(ctx, w, e)
			if err != nil {
				return err
			}
			e = got
		}
		if err := p.saveRecord(ctx, w, store.PlanEntry{Slot: k, EntryID: e.ID, RecipeID: e.RecipeID, Written: entryPrint(e), Why: want[k].why, Requested: want[k].requested}); err != nil {
			return err
		}
	}
	for k, m := range w.made {
		if _, keep := want[k]; keep {
			continue
		}
		old, mine := w.mine(k)
		if !mine {
			continue
		}
		if err := p.deleteEntry(ctx, w, old, m); err != nil {
			return err
		}
		if err := p.Store.ForgetPlanEntry(ctx, w.start, k); err != nil {
			return err
		}
	}
	return nil
}

func leftoversKey(s plan.Slot) string {
	return strings.ToLower(plan.DayNames[s.Day+1][:3]) + "-leftovers"
}

func batchKey(batch string) string {
	if batch == "A" {
		return "sun-batch"
	}
	return "wed-batch"
}

// staples lists what the dinners of a batch share, to cook in one go.
func (p *Planner) staples(ctx context.Context, w *week, meals map[int]planMeal, batch string) ([]string, error) {
	read := func(ctx context.Context, _, id string) (mealie.Recipe, error) {
		return p.freshRecipe(ctx, w.household, id)
	}
	var list []grocery.Meal
	for i, s := range plan.Slots {
		m, ok := meals[i]
		if !ok || s.Batch != batch {
			continue
		}
		if err := p.expand(ctx, w.token, read, map[string]mealie.Recipe{}, &list,
			grocery.Meal{Date: w.day.AddDate(0, 0, s.Day), Type: s.Meal, Scale: m.scale}, m.recipeID, 0); err != nil {
			return nil, err
		}
	}
	return grocery.Staples(w.day, list), nil
}

// answer tells people what became of their requests: used ones are ticked,
// the others stay open with the reason. Failing here never fails the plan.
func (p *Planner) answer(ctx context.Context, start string, reqs []vikunja.Task, wishes []plan.Wish, got []int, recipes []plan.Recipe) {
	if len(reqs) == 0 {
		return
	}
	token, err := p.token(ctx, "vikunja")
	if err != nil {
		p.Log.Warn("answering requests", "err", err)
		return
	}
	day, _ := time.Parse(dateOnly, start)
	tag := "Week of " + day.Format("Jan 2") + ": "
	for i, r := range reqs {
		msg, used := wishes[i].Reason, got[i] >= 0
		switch {
		case used && wishes[i].Skip:
			msg = "nothing planned for " + plan.Slots[got[i]].Name() + "."
		case used:
			msg = recipes[wishes[i].Recipe].Name + " on " + plan.Slots[got[i]].Name() + "."
		case msg == "":
			msg = "didn't fit this time."
		}
		_, raw, err := p.Vikunja.GetTask(ctx, token, r.ID)
		if err != nil {
			p.Log.Warn("answering a request", "task", r.ID, "err", err)
			continue
		}
		if done, _ := raw["done"].(bool); done {
			continue // withdrawn in the meantime
		}
		desc, _ := raw["description"].(string)
		if strings.Contains(plain(desc), strings.TrimSpace(tag)) && !used {
			continue // said already
		}
		raw["description"] = desc + "<p>" + html.EscapeString(tag+msg) + "</p>"
		if used {
			raw["done"] = true
		}
		if _, err := p.Vikunja.UpdateTask(ctx, token, r.ID, raw); err != nil {
			p.Log.Warn("answering a request", "task", r.ID, "err", err)
		}
	}
}

func plain(h string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tags.ReplaceAllString(h, " "))), " ")
}

// Settings are the saved ones over this install's defaults.
func (p *Planner) Settings(ctx context.Context) (plan.Settings, error) {
	s, _, err := p.SettingsRev(ctx)
	return s, err
}

// SettingsRev is Settings, and which revision they are; see
// store.ReplaceSettings.
func (p *Planner) SettingsRev(ctx context.Context) (plan.Settings, string, error) {
	s := p.Defaults
	if s.Servings == 0 {
		s = plan.Defaults()
	}
	rev, err := p.Store.SettingsRev(ctx, &s)
	return s, rev, err
}
