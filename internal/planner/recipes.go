package planner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
	"meal-planner/internal/schedule"
	"meal-planner/internal/store"
)

// The household's recipes: Mealie reads and keeps them, and this is where
// people look at them. Editing here is the one thing that changes a recipe for
// good. A person does it, and the last edit can be taken back.

var (
	// ErrNoRecipe: a web page had no recipe that Mealie could read.
	ErrNoRecipe = errors.New("no recipe could be read there")
	// ErrBadEdit: what was typed can't be saved; the error says why.
	ErrBadEdit = errors.New("not saved")
)

// RecipeCard is a recipe in a list.
type RecipeCard struct {
	ID, Name, Image string
	Minutes         int
	Main, New       bool
	KeptOut         string // why it isn't planned by itself
}

// FindRecipes lists the recipes that have all the words of q in their name,
// ingredients or tags; "" = all.
func (p *Planner) FindRecipes(ctx context.Context, q string) ([]RecipeCard, error) {
	token, err := p.mealieToken(ctx)
	if err != nil {
		return nil, err
	}
	st, err := p.Settings(ctx)
	if err != nil {
		return nil, err
	}
	all, err := p.library(ctx, token, st, nil)
	if err != nil {
		return nil, err
	}
	var out []RecipeCard
	for _, r := range all {
		text := " " + plan.FoodWords(strings.Join(slices.Concat([]string{r.Name, r.Protein, r.Grain}, r.Foods, r.Labels), " ")) + " "
		if slices.ContainsFunc(strings.Fields(plan.FoodWords(q)), func(w string) bool { return !strings.Contains(text, " "+w) }) {
			continue
		}
		full := p.known(r.ID)
		out = append(out, RecipeCard{ID: r.ID, Name: r.Name, Image: string(full.Image), Minutes: r.Minutes, Main: r.IsMain(), New: r.Suggested, KeptOut: r.Kept.Out()})
	}
	return out, nil
}

func (p *Planner) mealieToken(ctx context.Context) (string, error) {
	if p.Mealie == nil {
		return "", errors.New("MEALS_MEALIE_URL is not set")
	}
	return p.token(ctx, "mealie")
}

// known is a recipe that library has just read; empty when it was changed that
// very moment.
func (p *Planner) known(id string) mealie.Recipe {
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()
	if c, ok := p.cache[id]; ok {
		return *c.recipe
	}
	return mealie.Recipe{}
}

func (p *Planner) forget(id string) {
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()
	delete(p.cache, id)
}

// RecipeView is a recipe to read.
type RecipeView struct {
	ID, Slug, Name, Image, About, Source string
	Minutes                              int
	Servings                             float64
	Lines                                []CookLine
	Steps                                []mealie.Step
	Notes                                []mealie.Step
	Facts                                []string // per serving
	Main, CanUndo                        bool
	Plan                                 []PlanOption
	Warn                                 []string // it has something that is kept out
	Labels                               string   // what goes with an allergy
	Rather                               []string
}

// PlanOption is a meal that a recipe can be planned for.
type PlanOption struct{ Week, Slot, Label string }

func (p *Planner) Recipe(ctx context.Context, id string) (RecipeView, error) {
	var v RecipeView
	token, err := p.mealieToken(ctx)
	if err != nil {
		return v, err
	}
	r, err := p.Mealie.Recipe(ctx, token, id)
	if err != nil {
		return v, err
	}
	d := plan.Describe(r)
	v = RecipeView{ID: r.ID, Slug: r.Slug, Name: r.Name, Image: string(r.Image), About: plain(r.Description), Minutes: d.Minutes, Servings: r.Servings, Steps: cookSteps(r), Main: d.IsMain(), Facts: facts(r.Nutrition)}
	st, err := p.Settings(ctx)
	if err != nil {
		return v, err // and not a page without its warnings
	}
	k := p.kept(ctx, token, st, r)
	v.Warn, v.Labels, v.Rather = k.Warnings(), k.Labels(), ratherNot(k)
	if u, err := url.Parse(r.Source); err == nil && (u.Scheme == "https" || u.Scheme == "http") {
		v.Source = u.String()
	}
	for _, in := range r.Ingredients {
		l, _ := ingredientText(in)
		v.Lines = append(v.Lines, CookLine{Title: in.Title, Text: cookLine(l, &in, 1)})
	}
	for _, n := range r.Notes {
		v.Notes = append(v.Notes, mealie.Step{Title: plain(n.Title), Text: plain(n.Text)})
	}
	if e, err := p.Store.RecipeEdit(ctx, r.ID); err == nil {
		v.CanUndo = e.After == editPrint(r)
	} else if !errors.Is(err, store.ErrNotFound) {
		return v, err
	}
	return v, nil
}

func facts(n *mealie.Nutrition) []string {
	have := perServing(n)
	var out []string
	for _, x := range [][2]string{{"calories", " "}, {"protein", " g "}, {"carbs", " g "}, {"fat", " g "}} {
		if q, ok := have[x[0]]; ok {
			out = append(out, fmt.Sprint(q)+x[1]+x[0])
		}
	}
	return out
}

// leadingNumber: "512.4 kcal" is 512.4.
func leadingNumber(s string) string {
	s = strings.TrimSpace(s)
	if end := strings.IndexFunc(s, func(c rune) bool { return (c < '0' || c > '9') && c != '.' }); end >= 0 {
		s = s[:end]
	}
	return s
}

// PlanOptions lists the meals from today on, this week and the next, and what
// is there now.
func (p *Planner) PlanOptions(ctx context.Context, now time.Time) ([]PlanOption, error) {
	var out []PlanOption
	weeks, err := p.readWeeks(ctx, schedule.ThisWeek(now), schedule.Week(now))
	if err != nil {
		return nil, err
	}
	for _, w := range weeks {
		have, err := p.planned(ctx, w)
		if err != nil {
			return nil, err
		}
		for i, s := range plan.Slots {
			day := w.day.AddDate(0, 0, s.Day)
			if day.Format(dateOnly) < now.Format(dateOnly) {
				continue
			}
			there := "nothing yet"
			if e, ok := w.entries[i]; have[i] != nil {
				there = "now " + have[i].Name
			} else if ok {
				there = "now " + firstNonEmpty(e.Title, e.Text, "a note")
			}
			out = append(out, PlanOption{w.start, s.Key, day.Format("Mon Jan 2") + ", " + s.Meal + " (" + oneLine(there, 60) + ")"})
		}
	}
	return out, nil
}

// ImportRecipe has Mealie read a recipe from a web page and splits its
// ingredients. It returns the recipe's id; one that is there already isn't
// imported again.
func (p *Planner) ImportRecipe(ctx context.Context, link string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		return "", fmt.Errorf("%w: that isn't a web address", ErrBadEdit)
	}
	u.Fragment = ""
	token, err := p.mealieToken(ctx)
	if err != nil {
		return "", err
	}
	all, err := p.Mealie.Recipes(ctx, token)
	if err != nil {
		return "", err
	}
	bare := func(s string) string {
		s, _, _ = strings.Cut(s, "#")
		return strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://"), "/")
	}
	for _, r := range all {
		if r.Source != "" && bare(r.Source) == bare(u.String()) {
			return r.ID, nil
		}
	}
	slug, err := p.Mealie.ImportURL(ctx, token, u.String())
	if err != nil || slug == "" {
		if err == nil || ctx.Err() == nil && !errors.Is(err, mealie.ErrUnauthorized) && strings.Contains(err.Error(), "HTTP 4") {
			err = ErrNoRecipe
		}
		return "", err
	}
	r, err := p.Mealie.Recipe(ctx, token, slug)
	if err != nil {
		return "", err
	}
	// From a page without one, Mealie makes a recipe that says so.
	if usable := func(n int, text string) bool { return n > 0 && !strings.Contains(text, "Could not detect") }; len(r.Ingredients) == 0 || len(r.Instructions) == 0 ||
		!usable(len(r.Ingredients), r.Ingredients[0].Display+r.Ingredients[0].Note) || !usable(len(r.Instructions), r.Instructions[0].Text) {
		return "", errors.Join(ErrNoRecipe, unlessGone(p.Mealie.DeleteRecipe(ctx, token, slug)))
	}
	if _, err := p.Mealie.ParseIngredients(ctx, token, slug); err != nil {
		p.Log.Warn("splitting a recipe's ingredients", "err", err) // the week's page offers to try again
	}
	p.forget(r.ID)
	return r.ID, nil
}

// RecipeText is a recipe as text to edit: an ingredient a line, steps with an
// empty line between them, and a heading after a "#".
type RecipeText struct {
	ID, Name, Ingredients, Steps string
	Servings, Minutes            string
	Rev                          string // the recipe it was made from
}

const heading = "# "

func lineTexts(r mealie.Recipe) []string {
	var out []string
	for _, in := range r.Ingredients {
		l, _ := ingredientText(in)
		out = append(out, firstNonEmpty(oneLine(mealie.Unmarked(plain(in.Display)), 500), oneLine(l.String(), 500), "-"))
	}
	return out
}

func stepTexts(r mealie.Recipe) []string {
	var out []string
	for _, s := range r.Instructions {
		var ls []string
		for _, l := range strings.Split(strings.ReplaceAll(s.Text, "\r", ""), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				ls = append(ls, l)
			}
		}
		out = append(out, firstNonEmpty(strings.Join(ls, "\n"), "-"))
	}
	return out
}

// editPrint: is it still the recipe that somebody has in front of them?
func editPrint(r mealie.Recipe) string {
	b, _ := json.Marshal([]any{r.Name, r.Servings, plan.Describe(r).Minutes, r.Ingredients, r.Instructions})
	return fingerprint(string(b), "")
}

func (p *Planner) RecipeText(ctx context.Context, id string) (RecipeText, error) {
	var x RecipeText
	token, err := p.mealieToken(ctx)
	if err != nil {
		return x, err
	}
	r, err := p.Mealie.Recipe(ctx, token, id)
	if err != nil {
		return x, err
	}
	x = RecipeText{ID: r.ID, Name: r.Name, Rev: editPrint(r)}
	if r.Servings > 0 {
		x.Servings = short(r.Servings)
	}
	if m := plan.Describe(r).Minutes; m > 0 {
		x.Minutes = fmt.Sprint(m)
	}
	var ls, ss []string
	for i, t := range lineTexts(r) {
		if h := oneLine(r.Ingredients[i].Title, 200); h != "" {
			ls = append(ls, heading+h)
		}
		ls = append(ls, t)
	}
	for i, t := range stepTexts(r) {
		if h := oneLine(r.Instructions[i].Title, 200); h != "" {
			t = heading + h + "\n" + t
		}
		ss = append(ss, t)
	}
	x.Ingredients, x.Steps = strings.Join(ls, "\n"), strings.Join(ss, "\n\n")
	return x, nil
}

// keep finds the recipe's own line for each text. One that reads the same is
// kept with all that Mealie knows about it.
func keep(have []string, want []mealie.EditLine) []mealie.EditLine {
	used := map[int]bool{}
	for i := range want {
		want[i].From = -1
		for k, t := range have {
			if !used[k] && t == want[i].Text {
				want[i].From, used[k] = k, true
				break
			}
		}
	}
	return want
}

func readLines(text string) []mealie.EditLine {
	var out []mealie.EditLine
	title := ""
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		if h, ok := strings.CutPrefix(l, "#"); ok {
			title = oneLine(strings.TrimLeft(h, "#"), 200)
			continue
		}
		out = append(out, mealie.EditLine{Title: title, Text: oneLine(l, 500)})
		title = ""
	}
	return out
}

func readSteps(text string) []mealie.EditLine {
	var out []mealie.EditLine
	title := ""
	for _, block := range paragraph.Split(strings.ReplaceAll(text, "\r", ""), -1) {
		var ls []string
		for _, l := range strings.Split(block, "\n") {
			if l = strings.TrimSpace(l); l == "" {
				continue
			}
			if h, ok := strings.CutPrefix(l, "#"); ok && len(ls) == 0 {
				title = oneLine(strings.TrimLeft(h, "#"), 200)
				continue
			}
			ls = append(ls, l)
		}
		if len(ls) > 0 {
			out = append(out, mealie.EditLine{Title: title, Text: strings.Join(ls, "\n")})
			title = ""
		}
	}
	return out
}

// EditRecipe changes a recipe for good, as somebody typed it.
func (p *Planner) EditRecipe(ctx context.Context, x RecipeText) error {
	bad := func(why string) error { return fmt.Errorf("%w: %s", ErrBadEdit, why) }
	e := mealie.Edit{Name: oneLine(x.Name, 200), Lines: readLines(x.Ingredients), Steps: readSteps(x.Steps)}
	if e.Name == "" {
		return bad("the recipe needs a name")
	}
	if len(e.Lines) == 0 || len(e.Steps) == 0 {
		return bad("the ingredients and the steps can't be empty")
	}
	if len(e.Lines) > 200 || len(e.Steps) > 200 {
		return bad("that is too long for a recipe")
	}
	if x.Servings != "" {
		if _, err := fmt.Sscan(x.Servings, &e.Servings); err != nil || !(e.Servings > 0 && e.Servings <= 100) {
			return bad("say how many it serves, from 1 to 100")
		}
	}
	if x.Minutes != "" {
		if _, err := fmt.Sscan(x.Minutes, &e.Minutes); err != nil || e.Minutes < 1 || e.Minutes > 5000 {
			return bad("say how many minutes it takes")
		}
	}
	token, err := p.mealieToken(ctx)
	if err != nil {
		return err
	}
	p.editMu.Lock()
	defer p.editMu.Unlock()
	r, err := p.Mealie.Recipe(ctx, token, x.ID)
	if err != nil {
		return err
	}
	if editPrint(r) != x.Rev {
		return ErrStale
	}
	if e.Minutes == plan.Describe(r).Minutes {
		e.Minutes = 0 // as it is: leave how it's split into prep and cooking
	}
	e.Lines, e.Steps = keep(lineTexts(r), e.Lines), keep(stepTexts(r), e.Steps)
	before, err := p.Mealie.EditRecipe(ctx, token, r.ID, e)
	if err != nil {
		return err
	}
	p.forget(r.ID)
	// From here on it's saved: what follows can only make it better.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	now, err := p.Mealie.Recipe(ctx, token, r.ID)
	if err == nil {
		if _, perr := p.Mealie.ParseIngredients(ctx, token, now.Slug); perr != nil {
			p.Log.Warn("splitting a recipe's ingredients", "err", perr)
		}
		now, err = p.Mealie.Recipe(ctx, token, r.ID)
	}
	p.forget(r.ID)
	if err != nil {
		p.Log.Warn("reading an edited recipe back; it can't be undone", "err", err)
		return p.Store.ForgetRecipeEdit(ctx, r.ID)
	}
	b, err := json.Marshal(before)
	if err != nil {
		return err
	}
	return p.Store.SaveRecipeEdit(ctx, r.ID, store.RecipeEdit{Before: b, After: editPrint(now)})
}

// UndoEdit puts a recipe back as it was before the last edit here.
func (p *Planner) UndoEdit(ctx context.Context, id string) error {
	token, err := p.mealieToken(ctx)
	if err != nil {
		return err
	}
	p.editMu.Lock()
	defer p.editMu.Unlock()
	r, err := p.Mealie.Recipe(ctx, token, id)
	if err != nil {
		return err
	}
	e, err := p.Store.RecipeEdit(ctx, r.ID)
	if errors.Is(err, store.ErrNotFound) {
		return ErrGone
	}
	if err != nil {
		return err
	}
	if e.After != editPrint(r) {
		return ErrStale
	}
	var fields map[string]any
	if err := json.Unmarshal(e.Before, &fields); err != nil {
		return err
	}
	if err := p.Mealie.PatchRecipe(ctx, token, r.Slug, fields); err != nil {
		return err
	}
	p.forget(r.ID)
	return p.Store.ForgetRecipeEdit(ctx, r.ID)
}

// Picture reads a recipe's picture.
func (p *Planner) Picture(ctx context.Context, id string, large bool) ([]byte, string, error) {
	token, err := p.mealieToken(ctx)
	if err != nil {
		return nil, "", err
	}
	size := "min-original"
	if large {
		size = "original"
	}
	return p.Mealie.Picture(ctx, token, id, size)
}
