package mealie

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Step is one step of a recipe's instructions.
type Step struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// CopyLine is an ingredient of a copy.
type CopyLine struct {
	// From is the original's line it keeps, counted from 0, at most with
	// another Quantity; -1 = a new line.
	From     int
	Quantity float64
	Unit     string // by name; "" = pieces
	Food     string
	Note     string
	Title    string // the heading over it; "" = the one it has
}

// Copy is what differs in a copy of a recipe. The rest stays: the picture,
// the categories, the servings and where it came from.
type Copy struct {
	Name, Description string
	Minutes           int // 0 = as in the original
	Tag               string
	Lines             []CopyLine
	Steps             []string
	Titles            []string // the steps' headings, where they have any
}

// CopyRecipe makes a changed copy of a recipe; the original isn't touched. If
// anything fails, the copy is taken away again.
func (c *Client) CopyRecipe(ctx context.Context, token, slug string, x Copy) (Recipe, error) {
	var out Recipe
	// As maps: whatever this client doesn't know about must survive.
	var old struct {
		Ingredients []map[string]any `json:"recipeIngredient"`
		Tags        []Organizer      `json:"tags"`
	}
	if err := c.get(ctx, token, "/api/recipes/"+url.PathEscape(slug), &old); err != nil {
		return out, err
	}
	lines, err := c.copyLines(ctx, token, old.Ingredients, x.Lines)
	if err != nil {
		return out, err
	}
	tag, err := c.Tag(ctx, token, x.Tag)
	if err != nil {
		return out, err
	}
	tags := []Organizer{tag}
	for _, t := range old.Tags {
		if !strings.EqualFold(t.Name, "suggested") && !strings.EqualFold(t.Name, x.Tag) {
			tags = append(tags, t)
		}
	}
	steps := []map[string]any{}
	for i, s := range x.Steps {
		title := ""
		if i < len(x.Titles) {
			title = x.Titles[i]
		}
		steps = append(steps, map[string]any{"title": title, "text": s, "ingredientReferences": []any{}})
	}
	var made Recipe
	if err := c.do(ctx, token, http.MethodPost, "/api/recipes/"+url.PathEscape(slug)+"/duplicate", map[string]any{"name": x.Name}, &made); err != nil {
		return out, err
	}
	if made.Slug == "" || made.Slug == slug {
		return out, errors.New("mealie didn't say what the copy is called")
	}
	fields := map[string]any{
		"description": x.Description, "recipeIngredient": lines, "recipeInstructions": steps, "tags": tags,
		"nutrition": map[string]any{}, // it was the original's
	}
	if x.Minutes > 0 {
		fields["totalTime"], fields["prepTime"], fields["performTime"] = fmt.Sprintf("%d minutes", x.Minutes), nil, nil
	}
	err = c.PatchRecipe(ctx, token, made.Slug, fields)
	if err == nil {
		out, err = c.Recipe(ctx, token, made.Slug)
	}
	if err == nil && (len(out.Ingredients) != len(x.Lines) || len(out.Instructions) != len(x.Steps)) {
		err = errors.New("mealie didn't save the whole copy")
	}
	if err != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		return Recipe{}, errors.Join(err, c.DeleteRecipe(ctx, token, made.Slug))
	}
	return out, nil
}

func (c *Client) copyLines(ctx context.Context, token string, old []map[string]any, want []CopyLine) ([]map[string]any, error) {
	var foods, units []map[string]any
	all := func(path string, to *[]map[string]any) error {
		var r struct {
			Items []map[string]any `json:"items"`
		}
		err := c.get(ctx, token, path+"?page=1&perPage=-1", &r)
		*to = r.Items
		return err
	}
	if err := all("/api/foods", &foods); err != nil {
		return nil, err
	}
	if err := all("/api/units", &units); err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, l := range want {
		in := map[string]any{"title": l.Title, "note": l.Note, "quantity": l.Quantity, "unit": nil, "food": nil, "originalText": "", "display": ""}
		if l.From >= 0 {
			if l.From >= len(old) {
				return nil, errors.New("the recipe has changed since")
			}
			for k, v := range old[l.From] {
				in[k] = v
			}
			delete(in, "referenceId") // each line has its own
			if l.Title != "" {
				in["title"] = l.Title
			}
			if q, _ := in["quantity"].(float64); q == l.Quantity {
				out = append(out, in)
				continue
			}
			in["quantity"], in["display"] = l.Quantity, ""
		} else {
			f := named(foods, l.Food)
			if f == nil {
				if err := c.do(ctx, token, http.MethodPost, "/api/foods", map[string]any{"name": l.Food}, &f); err != nil {
					return nil, err
				}
				foods = append(foods, f)
			}
			in["food"] = f
			if u := named(units, l.Unit); u != nil {
				in["unit"] = u
			} else if l.Unit != "" { // one Mealie doesn't have: "1 jar" stays readable
				in["note"] = strings.TrimSuffix(l.Unit+", "+l.Note, ", ")
			}
		}
		out = append(out, in)
	}
	return out, nil
}

// named finds a food or unit by any of the names Mealie has for it.
func named(all []map[string]any, name string) map[string]any {
	name = strings.TrimSpace(name)
	for _, x := range all {
		for _, k := range []string{"name", "pluralName", "abbreviation", "pluralAbbreviation"} {
			if s, _ := x[k].(string); s != "" && strings.EqualFold(s, name) {
				return x
			}
		}
	}
	return nil
}
