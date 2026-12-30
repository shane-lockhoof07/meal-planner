package mealie

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Loose is a text that Mealie may also send as a number, or not at all.
type Loose string

func (l *Loose) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "null" || s == "false" || s == "true" || strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[") {
		s = ""
	}
	*l = Loose(s)
	return nil
}

// Nutrition is per serving, as the recipe's site gave it.
type Nutrition struct {
	Calories      Loose `json:"calories"`
	Protein       Loose `json:"proteinContent"`
	Carbohydrates Loose `json:"carbohydrateContent"`
	Fat           Loose `json:"fatContent"`
}

// EditLine is an ingredient or a step of an edited recipe.
type EditLine struct {
	From        int // the recipe's own, from 0, which it keeps; -1 = new
	Title, Text string
}

// Edit is what a person makes of a recipe.
type Edit struct {
	Name     string
	Servings float64 // 0 = leave it
	Minutes  int     // 0 = leave it
	Lines    []EditLine
	Steps    []EditLine
}

// edited are the fields an edit may change, in Mealie's names.
var edited = []string{"name", "recipeServings", "totalTime", "prepTime", "performTime", "recipeIngredient", "recipeInstructions"}

// EditRecipe changes a recipe for good, and returns those fields as they were.
func (c *Client) EditRecipe(ctx context.Context, token, id string, x Edit) (map[string]any, error) {
	// As maps: whatever this client doesn't know about must survive.
	var old map[string]any
	if err := c.get(ctx, token, "/api/recipes/"+url.PathEscape(id), &old); err != nil {
		return nil, err
	}
	slug, _ := old["slug"].(string)
	if slug == "" {
		return nil, errors.New("mealie didn't say what the recipe is called")
	}
	before := map[string]any{}
	for _, k := range edited {
		before[k] = old[k]
	}
	lines, err := editLines(old["recipeIngredient"], x.Lines, func(l EditLine) map[string]any {
		return map[string]any{"quantity": nil, "unit": nil, "food": nil, "note": l.Text, "originalText": l.Text, "display": l.Text}
	})
	if err != nil {
		return nil, err
	}
	steps, err := editLines(old["recipeInstructions"], x.Steps, func(l EditLine) map[string]any {
		return map[string]any{"text": l.Text, "ingredientReferences": []any{}}
	})
	if err != nil {
		return nil, err
	}
	fields := map[string]any{"name": x.Name, "recipeIngredient": lines, "recipeInstructions": steps}
	if x.Servings > 0 {
		fields["recipeServings"] = x.Servings
	}
	if x.Minutes > 0 {
		fields["totalTime"], fields["prepTime"], fields["performTime"] = fmt.Sprintf("%d minutes", x.Minutes), nil, nil
	}
	return before, c.PatchRecipe(ctx, token, slug, fields)
}

func editLines(old any, want []EditLine, fresh func(EditLine) map[string]any) ([]any, error) {
	all, _ := old.([]any)
	out := []any{}
	for _, l := range want {
		m := map[string]any{}
		if l.From >= 0 {
			if l.From >= len(all) {
				return nil, errors.New("the recipe has changed since")
			}
			had, _ := all[l.From].(map[string]any)
			for k, v := range had {
				m[k] = v
			}
		} else {
			m = fresh(l)
		}
		m["title"] = l.Title
		out = append(out, m)
	}
	return out, nil
}

// Picture reads a recipe's picture: "min-original" (small) or "original".
func (c *Client) Picture(ctx context.Context, token, id, size string) (data []byte, kind string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/media/recipes/"+url.PathEscape(id)+"/images/"+size+".webp", nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("mealie picture: %w", err)
	}
	defer resp.Body.Close()
	kind, _, _ = strings.Cut(resp.Header.Get("Content-Type"), ";")
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, "", ErrNotFound
	case resp.StatusCode != http.StatusOK:
		return nil, "", fmt.Errorf("mealie picture: HTTP %d", resp.StatusCode)
	case kind != "image/webp" && kind != "image/jpeg" && kind != "image/png":
		return nil, "", fmt.Errorf("mealie picture: it's a %q", kind)
	}
	if data, err = io.ReadAll(io.LimitReader(resp.Body, maxPicture+1)); err == nil && len(data) > maxPicture {
		err = errors.New("mealie picture: too large")
	}
	return data, kind, err
}

const maxPicture = 12 << 20
