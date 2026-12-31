package planner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"

	"meal-planner/internal/grocery"
	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
	"meal-planner/internal/schedule"
	"meal-planner/internal/store"
	"meal-planner/internal/vikunja"
)

const (
	groceriesWindow = 11 * time.Hour // started at 01:00, it keeps trying until noon
	noticeWindow    = 5 * time.Hour
	retryAfter      = 10 * time.Minute
	dateOnly        = "2006-01-02"
)

// Result counts what a run did to the list.
type Result struct {
	Items                                int // what the week needs
	Created, Updated, Removed, LeftAlone int
	Cents, Priced                        int // about what it costs, for so many of the items
}

// groceries makes the list when it's due, once a week.
func (p *Planner) groceries(ctx context.Context, now time.Time) error {
	at, due := p.GroceriesAt.Due(now, groceriesWindow)
	if !due || now.Before(p.groceriesNext) {
		return nil
	}
	if on, err := p.connected(ctx, "mealie"); err != nil || !on {
		return err
	}
	week := schedule.Week(at)
	if _, done, err := p.Store.Run(ctx, "groceries", week); err != nil || done {
		return err
	}
	if err := p.judge(ctx, week); err != nil {
		p.Log.Warn("settling the new recipes", "err", err)
	}
	res, err := p.UpdateGroceries(ctx, week)
	if err != nil {
		p.groceriesNext = now.Add(retryAfter)
		return fmt.Errorf("groceries: %w", err)
	}
	p.Log.Info("groceries done", "week", week, "items", res.Items, "created", res.Created,
		"updated", res.Updated, "removed", res.Removed, "left_alone", res.LeftAlone)
	return p.Store.FinishRun(ctx, "groceries", week, res.Items)
}

// groceriesNotice says in the morning how it went. After a failure, a later
// success is still announced.
func (p *Planner) groceriesNotice(ctx context.Context, now time.Time) error {
	at, due := p.GroceriesNoticeAt.Due(now, noticeWindow)
	if !due {
		return nil
	}
	if on, err := p.connected(ctx, "mealie"); err != nil || !on {
		return err
	}
	week := schedule.Week(at)
	items, done, err := p.Store.Run(ctx, "groceries", week)
	if err != nil {
		return err
	}
	if !done {
		return p.notifyAll(ctx, "groceries-failed", week, "The grocery list isn't ready",
			"Something went wrong overnight. It keeps trying until noon.", p.VikunjaLink)
	}
	waiting, err := p.Store.Waiting(ctx, "groceries", week)
	if err != nil || len(waiting) == 0 {
		return err
	}
	if items == 0 {
		return p.notifyAll(ctx, "groceries", week, "No grocery list this week", "Next week's plan has no recipes in it.", "")
	}
	link := p.VikunjaLink
	if _, proj, err := p.project(ctx, p.GroceriesProject); err == nil && link != "" {
		link = p.projectLink(proj.ID)
	}
	msg := fmt.Sprintf("%d items for next week.", items)
	if tasks, err := p.weekPreps(ctx, week, now.Location()); err != nil {
		p.Log.Warn("when to have shopped by", "err", err)
	} else if t := shopBefore(tasks, week); t != nil {
		msg += " Shop before " + t.When() + ": " + t.Meal + " needs a head start."
	}
	return p.notifyAll(ctx, "groceries", week, "The grocery list is ready", msg, link)
}

// GroceryList works out the week's list without writing it anywhere.
func (p *Planner) GroceryList(ctx context.Context, week string) (items []grocery.Item, cents, priced int, err error) {
	if items, err = p.groceryList(ctx, week, p.Mealie.Recipe); err != nil {
		return nil, 0, 0, err
	}
	return p.shelve(ctx, items)
}

// CopyGroceries writes a week's list to another project, to look at. It keeps
// no record of it: the household's own list, and what is ticked there, stays
// as it is. Only into an empty project, so it can't end up among other tasks.
func (p *Planner) CopyGroceries(ctx context.Context, week, title string) (int, error) {
	ctx = vikunja.WaitOutLimits(ctx)
	token, to, err := p.project(ctx, title)
	if err != nil {
		return 0, err
	}
	for _, own := range []string{p.GroceriesProject, p.RequestsProject} {
		if strings.EqualFold(strings.TrimSpace(to.Title), own) {
			return 0, fmt.Errorf("%q is the household's own list: copy to another project", to.Title)
		}
	}
	tasks, err := p.Vikunja.OpenTasks(ctx, token, to.ID)
	if err != nil {
		return 0, err
	}
	if len(tasks) > 0 {
		return 0, fmt.Errorf("%q has %d open task(s): copy to an empty project", to.Title, len(tasks))
	}
	items, _, _, err := p.GroceryList(ctx, week)
	if err != nil {
		return 0, err
	}
	for n, it := range items {
		if _, err := p.Vikunja.CreateTaskFields(ctx, token, to.ID, map[string]any{"title": it.Title, "description": it.HTML, "position": place(n)}); err != nil {
			return n, fmt.Errorf("after %d of %d items: %w", n, len(items), err)
		}
	}
	return len(items), nil
}

// splitRecipe reads a recipe, after having Mealie split any ingredient lines
// it only has as text: those can't be added up. Without that, it's still a list.
func (p *Planner) splitRecipe(ctx context.Context, token, id string) (mealie.Recipe, error) {
	r, err := p.Mealie.Recipe(ctx, token, id)
	if err != nil || plan.Describe(r).Unparsed == 0 {
		return r, err
	}
	n, err := p.Mealie.ParseIngredients(ctx, token, r.Slug)
	if err != nil {
		p.Log.Warn("splitting a recipe's ingredients", "err", err)
	}
	if err != nil || n == 0 {
		return r, ctx.Err()
	}
	p.cacheMu.Lock()
	delete(p.cache, r.ID)
	p.cacheMu.Unlock()
	return p.Mealie.Recipe(ctx, token, id)
}

// readRecipe is how a recipe is read: as it is, or split first.
type readRecipe func(ctx context.Context, token, id string) (mealie.Recipe, error)

func (p *Planner) groceryList(ctx context.Context, week string, read readRecipe) ([]grocery.Item, error) {
	start, err := time.Parse(dateOnly, week)
	if err != nil {
		return nil, err
	}
	if p.Mealie == nil {
		return nil, errors.New("MEALS_MEALIE_URL is not set")
	}
	token, err := p.token(ctx, "mealie")
	if err != nil {
		return nil, err
	}
	entries, err := p.Mealie.Plan(ctx, token, week, start.AddDate(0, 0, 6).Format(dateOnly))
	if err != nil {
		return nil, err
	}
	recipes := map[string]mealie.Recipe{}
	var meals []grocery.Meal
	for _, e := range entries {
		if e.RecipeID == "" {
			continue // a note: leftovers, eating out
		}
		day, err := time.Parse(dateOnly, e.Date)
		if err != nil {
			return nil, fmt.Errorf("plan entry %d: %w", e.ID, err)
		}
		if day.Before(start) {
			day = start // an entry for "any day this week"
		}
		scale := e.RecipeScale
		if scale <= 0 {
			scale = 1
		}
		m := grocery.Meal{Date: day, Type: e.Type, Scale: scale}
		if err := p.expand(ctx, token, read, recipes, &meals, m, e.RecipeID, 0); err != nil {
			return nil, err
		}
	}
	st, err := p.Settings(ctx)
	if err != nil {
		return nil, err
	}
	items := grocery.Build(start, meals, st.Never()...)
	k := p.foodRules(st)
	for i, it := range items {
		if x := k.OnLabel(firstNonEmpty(it.Food, it.Title)); x != "" && it.Key != "check" {
			items[i].HTML += "<p>" + html.EscapeString(x) + "</p>"
		}
	}
	return items, nil
}

// expand adds a recipe, and any recipes it uses as ingredients.
func (p *Planner) expand(ctx context.Context, token string, read readRecipe, seen map[string]mealie.Recipe, meals *[]grocery.Meal,
	m grocery.Meal, id string, depth int) error {
	if depth > 4 {
		return errors.New("recipes use each other in a loop")
	}
	r, ok := seen[id]
	if !ok {
		var err error
		if r, err = read(ctx, token, id); err != nil {
			return err
		}
		seen[id] = r
	}
	m.Recipe, m.Lines = r.Name, nil
	for _, in := range r.Ingredients {
		if in.Referenced == nil || in.Referenced.ID == "" {
			m.Lines = append(m.Lines, in)
			continue
		}
		sub := m
		if in.Quantity != nil && *in.Quantity > 0 {
			sub.Scale *= *in.Quantity
		}
		if err := p.expand(ctx, token, read, seen, meals, sub, in.Referenced.ID, depth+1); err != nil {
			return err
		}
	}
	*meals = append(*meals, m)
	return nil
}

// MakeGroceries brings the list in line with the plan. It only ever changes
// tasks it made and nobody has touched since: ticked, edited, deleted and
// hand-added items stay as people left them.
func (p *Planner) MakeGroceries(ctx context.Context, week string) (Result, error) {
	var res Result
	// A long list is more calls than Vikunja takes in a minute.
	ctx = vikunja.WaitOutLimits(ctx)
	want, err := p.groceryList(ctx, week, p.splitRecipe)
	if err != nil {
		return res, err
	}
	if want, res.Cents, res.Priced, err = p.shelve(ctx, want); err != nil {
		return res, err
	}
	token, proj, err := p.project(ctx, p.GroceriesProject)
	if err != nil {
		return res, err
	}
	made, err := p.Store.GroceryItems(ctx, week)
	if err != nil {
		return res, err
	}
	// All at once: reading them one by one can use up Vikunja's limit.
	tasks, err := p.Vikunja.OpenTasks(ctx, token, proj.ID)
	if err != nil {
		return res, err
	}
	open := map[int64]vikunja.Task{}
	for _, t := range tasks {
		open[t.ID] = t
	}
	res.Items = len(want)
	wanted := map[string]bool{}
	keep := map[int64]bool{} // tasks that are still an item
	var orphans map[string]int64
	for n, it := range want {
		mark := fingerprint(it.Title, it.HTML)
		g, exists := made[it.Key]
		// A list made when each of Mealie's foods was its own item: one of
		// those tasks becomes this item, and the others go. If someone ticked
		// or changed any of them, they all stay, or it might be bought twice
		// or not at all.
		touched := false
		for _, key := range append([]string{it.Key}, it.Foods...) {
			old, ok := made[key]
			if !ok {
				continue
			}
			if t, isOpen := open[old.TaskID]; !isOpen || !asWritten(t, old) {
				touched = true
			}
			if !exists {
				g, exists = old, true
			}
		}
		if touched {
			for _, key := range append([]string{it.Key}, it.Foods...) {
				wanted[key] = true
			}
			res.LeftAlone++
			continue
		}
		wanted[it.Key] = true
		if !exists {
			if orphans == nil {
				if orphans, err = p.orphans(ctx, tasks); err != nil {
					return res, err
				}
			}
			id, found := orphans[mark]
			if !found {
				t, err := p.Vikunja.CreateTaskFields(ctx, token, proj.ID, map[string]any{"title": it.Title, "description": it.HTML, "position": place(n)})
				if err != nil {
					return res, err
				}
				id = t.ID
			}
			if err := p.Store.SaveGroceryItem(ctx, week, store.GroceryItem{Key: it.Key, TaskID: id, Written: mark}); err != nil {
				return res, err
			}
			res.Created++
			continue
		}
		keep[g.TaskID] = true
		if g.Written == mark && g.Key == it.Key {
			continue
		}
		raw, mine, err := p.untouched(ctx, token, g)
		if err != nil {
			return res, err
		}
		if !mine { // just now
			for _, key := range it.Foods {
				wanted[key] = true
			}
			res.LeftAlone++
			continue
		}
		had, _ := raw["description"].(string)
		raw["title"], raw["description"] = it.Title, grocery.KeepTicks(had, it.HTML)
		if _, err := p.Vikunja.UpdateTask(ctx, token, g.TaskID, raw); err != nil {
			return res, err
		}
		if err := p.Store.SaveGroceryItem(ctx, week, store.GroceryItem{Key: it.Key, TaskID: g.TaskID, Written: mark}); err != nil {
			return res, err
		}
		res.Updated++
	}
	for key, g := range made {
		if wanted[key] {
			continue
		}
		if keep[g.TaskID] { // it has a new key now
			if err := p.Store.ForgetGroceryItem(ctx, week, key); err != nil {
				return res, err
			}
			continue
		}
		if t, ok := open[g.TaskID]; !ok || !asWritten(t, g) {
			res.LeftAlone++
			continue
		}
		_, mine, err := p.untouched(ctx, token, g)
		if err != nil {
			return res, err
		}
		if !mine {
			res.LeftAlone++
			continue
		}
		if err := p.Vikunja.DeleteTask(ctx, token, g.TaskID); err != nil && !errors.Is(err, vikunja.ErrNotFound) {
			return res, err
		}
		if err := p.Store.ForgetGroceryItem(ctx, week, key); err != nil {
			return res, err
		}
		res.Removed++
	}
	return res, nil
}

// place is where an item goes in the project's list. Without it, Vikunja puts
// each new task above the last, and the aisles come out backwards.
func place(n int) float64 { return float64(n+1) * 1000 }

// orphans finds open tasks that aren't on record, by fingerprint. A task whose
// creation was never recorded (a crash, a lost reply) is picked up again
// instead of being made twice.
func (p *Planner) orphans(ctx context.Context, open []vikunja.Task) (map[string]int64, error) {
	out := map[string]int64{}
	for _, t := range open {
		known, err := p.Store.GroceryTaskKnown(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		if !known {
			out[fingerprint(t.Title, t.Description)] = t.ID
		}
	}
	return out, nil
}

// asWritten reports whether a task is still as this service wrote it.
func asWritten(t vikunja.Task, g store.GroceryItem) bool {
	return !t.Done && fingerprint(t.Title, t.Description) == g.Written
}

// untouched reads a task again just before it's changed or removed: someone
// may have ticked it since the list was read.
func (p *Planner) untouched(ctx context.Context, token string, g store.GroceryItem) (map[string]any, bool, error) {
	t, raw, err := p.Vikunja.GetTask(ctx, token, g.TaskID)
	if errors.Is(err, vikunja.ErrNotFound) {
		return nil, false, nil // deleted by someone: don't bring it back
	}
	if err != nil {
		return nil, false, err
	}
	return raw, asWritten(t, g), nil
}

var tags = regexp.MustCompile(`<[^>]*>`)

// fingerprint identifies a task's text, whatever markup an editor puts around it.
func fingerprint(title, descHTML string) string {
	text := html.UnescapeString(tags.ReplaceAllString(descHTML, " "))
	sum := sha256.Sum256([]byte(strings.TrimSpace(title) + "\n" + strings.Join(strings.Fields(text), " ")))
	return hex.EncodeToString(sum[:])
}
