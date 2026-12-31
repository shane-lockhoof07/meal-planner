package planner

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"meal-planner/internal/grocery"
	"meal-planner/internal/mealie"
)

// maxFeedDays is how many days one request may ask for.
const maxFeedDays = 8

// ErrDays is a range of days that can't be answered.
var ErrDays = errors.New("from and to must be days (YYYY-MM-DD), at most 8 of them")

// FeedMeal is a lunch or dinner as another app needs it to work out what a
// serving holds, such as a food diary.
type FeedMeal struct {
	ID        int64  `json:"id"` // the plan entry's
	Date      string `json:"date"`
	Type      string `json:"type"` // lunch or dinner
	Name      string `json:"name"`
	RecipeID  string `json:"recipe_id"`
	UpdatedAt string `json:"updated_at"` // changes when the recipe does
	// Leftovers of the day before's dinner.
	Leftovers bool `json:"leftovers"`
	// Servings the ingredients make as they are listed; 0 = the recipe doesn't say.
	Servings    float64          `json:"servings"`
	Ingredients []FeedIngredient `json:"ingredients"`
}

type FeedIngredient struct {
	Text string `json:"text"` // the line as people read it
	Food string `json:"food"` // "" when Mealie hasn't split the line
	Note string `json:"note"`
	grocery.Measure
}

// Meals lists the lunches and dinners from one day to another that have a
// recipe. Meals out and other notes aren't in it.
func (p *Planner) Meals(ctx context.Context, from, to string) ([]FeedMeal, error) {
	first, err1 := time.Parse(dateOnly, from)
	last, err2 := time.Parse(dateOnly, to)
	if err1 != nil || err2 != nil || last.Before(first) || last.Sub(first) >= maxFeedDays*24*time.Hour {
		return nil, ErrDays
	}
	if p.Mealie == nil {
		return nil, errors.New("MEALS_MEALIE_URL is not set")
	}
	token, err := p.token(ctx, "mealie")
	if err != nil {
		return nil, err
	}
	// A day earlier too: the first lunch may be the dinner before it.
	entries, err := p.Mealie.Plan(ctx, token, first.AddDate(0, 0, -1).Format(dateOnly), to)
	if err != nil {
		return nil, err
	}
	dinner := map[string]string{}
	for _, e := range entries {
		if e.Type == "dinner" && e.RecipeID != "" {
			dinner[e.Date] = e.RecipeID
		}
	}
	h := &household{token: token, fresh: map[string]mealie.Recipe{}}
	var ids []string
	for _, e := range entries {
		if e.Date >= from && (e.Type == "lunch" || e.Type == "dinner") {
			ids = append(ids, e.RecipeID)
		}
	}
	p.readFresh(ctx, h, ids)
	out := []FeedMeal{}
	for _, e := range entries {
		if e.Date < from || e.Date > to || e.Type != "lunch" && e.Type != "dinner" {
			continue
		}
		m := FeedMeal{ID: e.ID, Date: e.Date, Type: e.Type, RecipeID: e.RecipeID}
		if m.RecipeID == "" && e.Type == "lunch" && strings.EqualFold(strings.TrimSpace(e.Title), "leftovers") {
			day, err := time.Parse(dateOnly, e.Date)
			if err != nil {
				continue
			}
			m.RecipeID, m.Leftovers = dinner[day.AddDate(0, 0, -1).Format(dateOnly)], true
		}
		if m.RecipeID == "" {
			continue
		}
		r, err := p.freshRecipe(ctx, h, m.RecipeID)
		if errors.Is(err, mealie.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		m.Name, m.Servings, m.UpdatedAt = r.Name, r.Servings, r.UpdatedAt
		if m.Ingredients, err = p.feedLines(ctx, token, r, 1, 0); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// FeedRecipe is one of the household's recipes, planned or not. Ingredients are
// only there when a single one is asked for.
type FeedRecipe struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Tags        []string         `json:"tags"`
	Servings    float64          `json:"servings"` // as in FeedMeal
	Ingredients []FeedIngredient `json:"ingredients,omitempty"`
}

func feedRecipe(r mealie.Recipe) FeedRecipe {
	out := FeedRecipe{ID: r.ID, Name: r.Name, Tags: []string{}, Servings: r.Servings}
	for _, t := range slices.Concat(r.Categories, r.Tags) {
		out.Tags = append(out.Tags, t.Name)
	}
	return out
}

// FeedRecipes lists every recipe, for another app to search. Reading each one's
// ingredients too would take a request to Mealie for every recipe.
func (p *Planner) FeedRecipes(ctx context.Context) ([]FeedRecipe, error) {
	token, err := p.mealieToken(ctx)
	if err != nil {
		return nil, err
	}
	all, err := p.Mealie.Recipes(ctx, token)
	if err != nil {
		return nil, err
	}
	out := []FeedRecipe{}
	for _, r := range all {
		out = append(out, feedRecipe(r))
	}
	return out, nil
}

// FeedRecipe is one recipe with its ingredients.
func (p *Planner) FeedRecipe(ctx context.Context, id string) (FeedRecipe, error) {
	token, err := p.mealieToken(ctx)
	if err != nil {
		return FeedRecipe{}, err
	}
	r, err := p.Mealie.Recipe(ctx, token, id)
	if err != nil {
		return FeedRecipe{}, err
	}
	out := feedRecipe(r)
	out.Ingredients, err = p.feedLines(ctx, token, r, 1, 0)
	return out, err
}

// feedLines lists a recipe's ingredients, and those of recipes used in it.
func (p *Planner) feedLines(ctx context.Context, token string, r mealie.Recipe, times float64, depth int) ([]FeedIngredient, error) {
	out := []FeedIngredient{}
	for _, in := range r.Ingredients {
		if in.Referenced != nil && in.Referenced.ID != "" && depth < 3 {
			n := times
			if in.Quantity != nil && *in.Quantity > 0 {
				n *= *in.Quantity
			}
			sub, err := p.recipe(ctx, token, in.Referenced.ID, "")
			if err != nil && !errors.Is(err, mealie.ErrNotFound) {
				return nil, err
			}
			if err == nil {
				more, err := p.feedLines(ctx, token, sub, n, depth+1)
				if err != nil {
					return nil, err
				}
				out = append(out, more...)
				continue
			}
		}
		x := FeedIngredient{Note: strings.TrimSpace(in.Note), Measure: grocery.MeasureOf(in, times),
			Text: strings.TrimSpace(mealie.Unmarked(firstNonEmpty(in.Display, in.OriginalText, in.Note)))}
		if in.Food != nil {
			x.Food = strings.TrimSpace(mealie.Unmarked(in.Food.Name))
		}
		if x.Text != "" || x.Food != "" {
			out = append(out, x)
		}
	}
	return out, nil
}
