package planner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
	"meal-planner/internal/store"
)

// Cooking a meal: its steps one by one, with tonight's amounts, and somebody
// to ask. What is swapped on the way counts for tonight only. The recipe
// stays as it is; keeping the swap means saving it as a recipe of its own.

var (
	// ErrNoCooking: nothing with a recipe is planned then.
	ErrNoCooking = errors.New("nothing to cook then")
	// ErrChanged: the plan has another recipe for that meal by now.
	ErrChanged = errors.New("another recipe is planned for that meal by now")
)

const (
	MealNow  = "now" // cooked from the recipe's page, not from the plan
	undoKept = 10    // swaps that can be taken back
	chatKept = 40    // turns
)

// CookMeal is a meal that is being cooked.
type CookMeal struct {
	Date, Meal, RecipeID string
	Scale                float64
}

// tonight is the recipe as it's cooked this time.
type tonight struct {
	Lines []VersionLine `json:"lines"`
	Steps []mealie.Step `json:"steps"`
	Swaps []Swap        `json:"swaps"`
}

// CookTurn is one thing said. Failed: there was no answer.
type CookTurn struct {
	You    bool       `json:"you,omitempty"`
	Text   string     `json:"text"`
	Failed bool       `json:"failed,omitempty"`
	Offer  *CookOffer `json:"offer,omitempty"`
}

// CookOffer is a change to the recipe that somebody can use tonight.
type CookOffer struct {
	Swaps  []Swap   `json:"swaps"`
	Brings []string `json:"brings,omitempty"` // common causes of trouble the recipe didn't have
	State  string   `json:"state"`            // offered | used | declined
	Result *tonight `json:"result"`
	// From: what it was worked out for. After another swap it no longer fits.
	From string `json:"from"`
}

type cookBody struct {
	Scale     float64    `json:"scale,omitempty"` // for MealNow
	Recipe    string     `json:"recipe"`          // the recipe's fingerprint when it was swapped
	Now       *tonight   `json:"now,omitempty"`   // nil = as in the recipe
	Before    []*tonight `json:"before,omitempty"`
	Chat      []CookTurn `json:"chat,omitempty"`
	SavedID   string     `json:"saved_id,omitempty"`
	SavedName string     `json:"saved_name,omitempty"`
}

// cooking is a meal with everything needed to show or change it.
type cooking struct {
	meal     CookMeal
	token    string
	recipe   mealie.Recipe
	body     cookBody
	outdated bool // the recipe has changed since it was swapped
	// What is in the recipes that it uses, by the line; see opens.
	inside map[int][]plan.Line
	unread map[int][]string

	noFacts bool // an eval without them; see cookfacts.go
}

// PlannedMeal finds what to cook for lunch or dinner on a day.
func (p *Planner) PlannedMeal(ctx context.Context, date, meal string) (CookMeal, error) {
	m := CookMeal{Date: date, Meal: meal, Scale: 1}
	if p.Mealie == nil {
		return m, errors.New("MEALS_MEALIE_URL is not set")
	}
	token, err := p.token(ctx, "mealie")
	if err != nil {
		return m, err
	}
	all, err := p.Mealie.Plan(ctx, token, date, date)
	if err != nil {
		return m, err
	}
	for _, e := range all {
		if e.Date == date && e.Type == meal && e.EndDate == "" && e.RecipeID != "" {
			if m.RecipeID = e.RecipeID; e.RecipeScale > 0 {
				m.Scale = e.RecipeScale
			}
			return m, nil
		}
	}
	return m, ErrNoCooking
}

// NextMeal is what somebody in the kitchen now is likely to cook: lunch until
// two, then dinner.
func (p *Planner) NextMeal(ctx context.Context, now time.Time) (CookMeal, error) {
	date := now.Format(dateOnly)
	if now.Hour() < 14 {
		if m, err := p.PlannedMeal(ctx, date, "lunch"); err == nil || !errors.Is(err, ErrNoCooking) {
			return m, err
		}
	}
	return p.PlannedMeal(ctx, date, "dinner")
}

func (p *Planner) readCooking(ctx context.Context, m CookMeal) (*cooking, error) {
	if p.Mealie == nil {
		return nil, errors.New("MEALS_MEALIE_URL is not set")
	}
	c := &cooking{meal: m}
	var err error
	if c.token, err = p.token(ctx, "mealie"); err != nil {
		return nil, err
	}
	if c.recipe, err = p.Mealie.Recipe(ctx, c.token, m.RecipeID); err != nil {
		return nil, err
	}
	c.meal.RecipeID = c.recipe.ID // it can be asked for by its slug
	b, err := p.Store.Cooking(ctx, m.Date, m.Meal, c.recipe.ID)
	if err == nil {
		err = json.Unmarshal(b, &c.body)
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if m.Meal == MealNow {
		c.meal.Scale = c.body.Scale
	}
	if c.meal.Scale <= 0 {
		c.meal.Scale = 1
	}
	// The lines point into the recipe: with another recipe they'd be wrong.
	if c.body.Recipe != recipePrint(c.recipe) {
		c.outdated = c.body.Now != nil
		c.body.Now, c.body.Before, c.body.Recipe = nil, nil, recipePrint(c.recipe)
		c.body.SavedID, c.body.SavedName = "", ""
	}
	p.opens(ctx, c)
	return c, nil
}

func recipePrint(r mealie.Recipe) string {
	b, _ := json.Marshal([]any{r.Ingredients, r.Instructions})
	return fingerprint(string(b), "")
}

func (p *Planner) saveCooking(ctx context.Context, c *cooking) error {
	if n := len(c.body.Chat); n > chatKept {
		c.body.Chat = c.body.Chat[n-chatKept:]
	}
	b, err := json.Marshal(c.body)
	if err != nil {
		return err
	}
	return p.Store.SaveCooking(ctx, c.meal.Date, c.meal.Meal, c.meal.RecipeID, b)
}

// changeCooking reads, changes and saves it, one at a time.
func (p *Planner) changeCooking(ctx context.Context, m CookMeal, do func(*cooking) error) error {
	p.cookMu.Lock()
	defer p.cookMu.Unlock()
	c, err := p.readCooking(ctx, m)
	if err != nil {
		return err
	}
	if err := do(c); err != nil {
		return err
	}
	return p.saveCooking(ctx, c)
}

// now is the recipe as it's cooked tonight.
func (c *cooking) now() *tonight {
	if c.body.Now != nil {
		return c.body.Now
	}
	t := &tonight{Steps: cookSteps(c.recipe)}
	for i, in := range c.recipe.Ingredients {
		l, _ := ingredientText(in)
		l.From = i
		t.Lines = append(t.Lines, l)
	}
	return t
}

func (t *tonight) print() string {
	b, _ := json.Marshal([]any{t.Lines, t.Steps})
	return fingerprint(string(b), "")
}

// own is the recipe's line that a line keeps; nil = it's new.
func (c *cooking) own(l VersionLine) *mealie.Ingredient {
	if l.From < 0 || l.From >= len(c.recipe.Ingredients) {
		return nil
	}
	return &c.recipe.Ingredients[l.From]
}

func (c *cooking) text(l VersionLine) string { return cookLine(l, c.own(l), c.meal.Scale) }

// CookView is a meal for the page.
type CookView struct {
	CookMeal
	Name, Serves string
	Scaled       bool // amounts in the text of the steps are the recipe's own
	Outdated     bool
	Lines        []CookLine
	Steps        []CookStep
	Swaps        []Swap
	Chat         []CookTurn
	SaveAs       string // a name for a version of its own
	SavedID      string
	SavedName    string
	Warn         []string // it has something that is kept out
	Labels       string   // what goes with an allergy
	Rather       []string
}

type CookLine struct {
	Title, Text, Food string
	New               bool
}

type CookStep struct {
	N           int
	Title, Text string
	Uses        []string
	Timers      []Timer
	Changed     bool
}

// Cook reads a meal to cook.
func (p *Planner) Cook(ctx context.Context, m CookMeal) (CookView, error) {
	c, err := p.readCooking(ctx, m)
	if err != nil {
		return CookView{}, err
	}
	st, err := p.Settings(ctx)
	if err != nil {
		return CookView{}, err
	}
	t := c.now()
	v := CookView{CookMeal: c.meal, Name: c.recipe.Name, Serves: servings(c.meal.Scale, c.recipe.Servings), Scaled: c.meal.Scale != 1, Outdated: c.outdated,
		Swaps: t.Swaps, Chat: slices.Clone(c.body.Chat), SavedID: c.body.SavedID, SavedName: c.body.SavedName, SaveAs: saveName(c.recipe.Name, t.Swaps)}
	for i, x := range v.Chat {
		if x.Offer != nil && x.Offer.State == "offered" && x.Offer.From != t.print() {
			gone := *x.Offer
			gone.State = "stale"
			v.Chat[i].Offer = &gone
		}
	}
	var foods, amounts []string
	for _, l := range t.Lines {
		x := CookLine{Title: c.title(l), Text: c.text(l), New: l.From < 0}
		if in := c.own(l); in != nil {
			old, _ := ingredientText(*in)
			x.New = old.Quantity != l.Quantity
			if in.Food != nil {
				x.Food = l.Food
			}
		} else {
			x.Food = l.Food
		}
		v.Lines, foods, amounts = append(v.Lines, x), append(foods, l.Food), append(amounts, x.Text)
	}
	was := cookSteps(c.recipe)
	for i, s := range t.Steps {
		x := CookStep{N: i + 1, Title: s.Title, Text: s.Text, Timers: readTimers(s.Text), Changed: i >= len(was) || was[i].Text != s.Text}
		for _, k := range usedIn(s.Text, foods) {
			x.Uses = append(x.Uses, amounts[k])
		}
		v.Steps = append(v.Steps, x)
	}
	k := p.foodRules(st)
	lines, unread := c.lines(t.Lines)
	kept := k.Look(c.recipe.Name, lines, unread)
	v.Warn, v.Labels, v.Rather = kept.Warnings(), kept.Labels(), c.ratherNot(k, kept)
	return v, nil
}

func saveName(name string, swaps []Swap) string {
	var with []string
	for _, s := range swaps {
		if s.To != "" && s.To != nothing && s.To != s.From && !strings.ContainsAny(s.To, "0123456789") {
			with = append(with, s.To)
		}
	}
	if len(with) == 0 || len(with) > 2 {
		return oneLine(name, 100) + " (my version)"
	}
	return oneLine(name, 80) + " with " + oneLine(strings.Join(with, " and "), 60)
}

// SetServings says how much to make of a recipe that isn't from the plan.
func (p *Planner) SetServings(ctx context.Context, m CookMeal, serves int) error {
	return p.changeCooking(ctx, m, func(c *cooking) error {
		has := c.recipe.Servings
		if serves < 1 || serves > 50 || m.Meal != MealNow {
			return errors.New("say for how many")
		}
		if has <= 0 {
			has = 4 // the usual, when the recipe doesn't say
		}
		c.body.Scale = float64(serves) / has
		return nil
	})
}

// AnswerOffer uses a change that was offered, or turns it down.
func (p *Planner) AnswerOffer(ctx context.Context, m CookMeal, turn int, use bool) error {
	return p.changeCooking(ctx, m, func(c *cooking) error {
		if turn < 0 || turn >= len(c.body.Chat) || c.body.Chat[turn].Offer == nil || c.body.Chat[turn].Offer.State != "offered" {
			return ErrGone
		}
		o := c.body.Chat[turn].Offer
		if !use {
			o.State = "declined"
			return nil
		}
		if o.Result == nil || o.From != c.now().print() {
			return ErrStale
		}
		c.body.Before = append(c.body.Before, c.body.Now)
		if n := len(c.body.Before); n > undoKept {
			c.body.Before = c.body.Before[n-undoKept:]
		}
		c.body.Now, o.State = o.Result, "used"
		c.body.SavedID, c.body.SavedName = "", ""
		return nil
	})
}

// UndoSwap takes back the last change of tonight.
func (p *Planner) UndoSwap(ctx context.Context, m CookMeal) error {
	return p.changeCooking(ctx, m, func(c *cooking) error {
		if c.body.Now == nil {
			return nil
		}
		c.body.Now = nil
		if n := len(c.body.Before); n > 0 {
			c.body.Now, c.body.Before = c.body.Before[n-1], c.body.Before[:n-1]
		}
		c.body.SavedID, c.body.SavedName = "", ""
		return nil
	})
}

// SaveMyVersion makes tonight's version a recipe of its own in Mealie. It
// returns the new recipe's id.
func (p *Planner) SaveMyVersion(ctx context.Context, m CookMeal, name string) (string, error) {
	id := ""
	err := p.changeCooking(ctx, m, func(c *cooking) error {
		if c.body.Now == nil {
			return errors.New("nothing was changed")
		}
		if c.body.SavedID != "" { // tapped twice
			id = c.body.SavedID
			return nil
		}
		t := c.body.Now
		if name = oneLine(name, 120); name == "" || strings.EqualFold(name, c.recipe.Name) {
			name = saveName(c.recipe.Name, t.Swaps)
		}
		x := mealie.Copy{Name: name, Tag: "my version", Description: fmt.Sprintf("\"%s\" as we cooked it: %s.", c.recipe.Name, swapList(t.Swaps))}
		for _, l := range t.Lines {
			x.Lines = append(x.Lines, mealie.CopyLine{From: l.From, Quantity: l.Quantity, Unit: l.Unit, Food: l.Food, Note: l.Note, Title: l.Title})
		}
		for _, s := range t.Steps {
			x.Steps, x.Titles = append(x.Steps, s.Text), append(x.Titles, s.Title)
		}
		made, err := p.Mealie.CopyRecipe(ctx, c.token, c.recipe.Slug, x)
		if err != nil {
			return err
		}
		undo := func(why error) error {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			return errors.Join(why, unlessGone(p.Mealie.DeleteRecipe(ctx, c.token, made.Slug)))
		}
		// The same dish, for planning: not both within a few weeks.
		copies, err := p.Store.RecipeCopies(ctx)
		if err != nil {
			return undo(err)
		}
		if err := p.Store.SaveRecipeCopy(ctx, made.ID, firstNonEmpty(copies[c.recipe.ID], c.recipe.ID), "mine"); err != nil {
			return undo(err)
		}
		id, c.body.SavedID, c.body.SavedName = made.ID, made.ID, made.Name
		return nil
	})
	return id, err
}

const nothing = "nothing"

func swapList(swaps []Swap) string {
	var out []string
	for _, s := range swaps {
		out = append(out, s.Say())
	}
	return strings.Join(out, "; ")
}

// Say is a swap in words.
func (s Swap) Say() string {
	switch {
	case s.From == "" || s.From == nothing:
		return s.To + " added"
	case s.To == "" || s.To == nothing:
		return "no " + s.From
	}
	return s.To + " instead of " + s.From
}
