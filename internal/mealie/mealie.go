// Package mealie is the small part of Mealie's API this service uses.
package mealie

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
)

var (
	ErrUnauthorized = errors.New("mealie refused the API token (wrong, expired or revoked)")
	ErrNotFound     = errors.New("mealie: not found")
)

type Client struct {
	base string
	http *http.Client
}

func New(baseURL string) *Client {
	return &Client{base: strings.TrimRight(baseURL, "/"), http: &http.Client{Timeout: 90 * time.Second}}
}

// Entry is one line of the meal plan. Without a RecipeID it is a note, e.g.
// "Leftovers".
type Entry struct {
	ID          int64   `json:"id"`
	Date        string  `json:"date"` // YYYY-MM-DD
	EndDate     string  `json:"endDate"`
	Type        string  `json:"entryType"` // lunch, dinner, side...
	Title       string  `json:"title"`
	Text        string  `json:"text"`
	RecipeID    string  `json:"recipeId"`
	RecipeScale float64 `json:"recipeScale"`
	GroupID     string  `json:"groupId,omitempty"`
	UserID      string  `json:"userId,omitempty"`
}

type Recipe struct {
	ID           string       `json:"id"`
	Slug         string       `json:"slug"`
	Name         string       `json:"name"`
	Servings     float64      `json:"recipeServings"`
	TotalTime    string       `json:"totalTime"`
	PrepTime     string       `json:"prepTime"`
	PerformTime  string       `json:"performTime"`
	TotalSeconds *int         `json:"totalTimeSeconds"`
	Categories   []Organizer  `json:"recipeCategory"`
	Tags         []Organizer  `json:"tags"`
	UpdatedAt    string       `json:"updatedAt"`
	Ingredients  []Ingredient `json:"recipeIngredient"`
	Instructions []Step       `json:"recipeInstructions"`
	Description  string       `json:"description"`
	Image        Loose        `json:"image"` // changes with the picture; "" = none
	Source       string       `json:"orgURL"`
	Nutrition    *Nutrition   `json:"nutrition,omitempty"`
	Notes        []Step       `json:"notes"`
}

// Organizer is a category or a tag.
type Organizer struct {
	ID      string `json:"id,omitempty"`
	GroupID string `json:"groupId,omitempty"`
	Name    string `json:"name"`
	Slug    string `json:"slug"`
}

type Ingredient struct {
	// Title is a heading over this and the lines after it: "For the sauce".
	Title    string   `json:"title"`
	Quantity *float64 `json:"quantity"`
	Unit     *Unit    `json:"unit"`
	Food     *Food    `json:"food"`
	// A recipe used as an ingredient; Quantity is how many times.
	Referenced   *Ref   `json:"referencedRecipe"`
	Note         string `json:"note"`
	Display      string `json:"display"`
	OriginalText string `json:"originalText"`
}

type Ref struct {
	ID string `json:"id"`
}

type Unit struct {
	Name             string  `json:"name"`
	PluralName       string  `json:"pluralName,omitempty"`
	StandardQuantity float64 `json:"standardQuantity"`
	StandardUnit     string  `json:"standardUnit"`
}

type Food struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	PluralName string `json:"pluralName,omitempty"`
	Label      *Label `json:"label"`
	// Households that marked the food as "on hand".
	OnHand []string `json:"householdsWithIngredientFood"`
}

// Label is the food's aisle.
type Label struct {
	Name string `json:"name"`
}

// Plan reads the entries from start to end (YYYY-MM-DD, both included).
func (c *Client) Plan(ctx context.Context, token, start, end string) ([]Entry, error) {
	var out []Entry
	for page := 1; page <= 20; page++ {
		q := url.Values{"start_date": {start}, "end_date": {end}, "include_week_entries": {"true"},
			"page": {fmt.Sprint(page)}, "perPage": {"100"}}
		var r struct {
			Items      []Entry `json:"items"`
			TotalPages int     `json:"total_pages"`
		}
		if err := c.get(ctx, token, "/api/households/mealplans?"+q.Encode(), &r); err != nil {
			return nil, err
		}
		for _, e := range r.Items {
			// Were the filter's name to change, Mealie would send every
			// entry there is: never buy for another week.
			if e.Date <= end && (e.Date >= start || e.EndDate >= start) {
				out = append(out, e)
			}
		}
		if page >= r.TotalPages {
			break
		}
	}
	return out, nil
}

func (c *Client) Recipe(ctx context.Context, token, id string) (Recipe, error) {
	var r Recipe
	err := c.get(ctx, token, "/api/recipes/"+url.PathEscape(id), &r)
	return r, err
}

// Recipes lists every recipe, without ingredients.
func (c *Client) Recipes(ctx context.Context, token string) ([]Recipe, error) {
	read := func(page int) (items []Recipe, pages int, err error) {
		var r struct {
			Items      []Recipe `json:"items"`
			TotalPages int      `json:"total_pages"`
		}
		err = c.get(ctx, token, fmt.Sprintf("/api/recipes?page=%d&perPage=100&orderBy=name&orderDirection=asc", page), &r)
		return r.Items, r.TotalPages, err
	}
	out, n, err := read(1)
	if err != nil || n < 2 {
		return out, err
	}
	// The first page says how many there are: the others come a few at once.
	pages, errs := make([][]Recipe, min(n, 50)-1), make([]error, min(n, 50)-1)
	var wg sync.WaitGroup
	turns := make(chan struct{}, 4)
	for i := range pages {
		turns <- struct{}{}
		wg.Go(func() {
			pages[i], _, errs[i] = read(i + 2)
			<-turns
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return append(out, slices.Concat(pages...)...), nil
}

// entryBody is what Mealie takes: a recipe, or a title, never an empty id.
func entryBody(e Entry) map[string]any {
	b := map[string]any{"date": e.Date, "entryType": e.Type, "title": e.Title, "text": e.Text, "recipeId": nil, "recipeScale": 1.0}
	if e.RecipeID != "" {
		b["recipeId"] = e.RecipeID
	}
	if e.RecipeScale > 0 {
		b["recipeScale"] = e.RecipeScale
	}
	return b
}

func (c *Client) CreateEntry(ctx context.Context, token string, e Entry) (Entry, error) {
	var out Entry
	err := c.do(ctx, token, http.MethodPost, "/api/households/mealplans", entryBody(e), &out)
	return out, err
}

// UpdateEntry saves an entry that was read with Plan.
func (c *Client) UpdateEntry(ctx context.Context, token string, e Entry) (Entry, error) {
	b := entryBody(e)
	b["id"], b["groupId"], b["userId"] = e.ID, e.GroupID, e.UserID
	var out Entry
	err := c.do(ctx, token, http.MethodPut, fmt.Sprintf("/api/households/mealplans/%d", e.ID), b, &out)
	return out, err
}

func (c *Client) DeleteEntry(ctx context.Context, token string, id int64) error {
	return c.do(ctx, token, http.MethodDelete, fmt.Sprintf("/api/households/mealplans/%d", id), nil, nil)
}

// ImportURL has Mealie fetch a recipe from a web page; it returns the slug.
func (c *Client) ImportURL(ctx context.Context, token, link string) (string, error) {
	var slug string
	err := c.do(ctx, token, http.MethodPost, "/api/recipes/create/url", map[string]any{"url": link, "includeTags": false, "includeCategories": true}, &slug)
	return slug, err
}

func (c *Client) DeleteRecipe(ctx context.Context, token, slug string) error {
	return c.do(ctx, token, http.MethodDelete, "/api/recipes/"+url.PathEscape(slug), nil, nil)
}

// PatchRecipe changes only the given fields.
func (c *Client) PatchRecipe(ctx context.Context, token, slug string, fields map[string]any) error {
	return c.do(ctx, token, http.MethodPatch, "/api/recipes/"+url.PathEscape(slug), fields, nil)
}

// Tag finds a tag by name, or makes it. (Asking for one by its slug gives a
// 500 when it doesn't exist, so the list it is.)
func (c *Client) Tag(ctx context.Context, token, name string) (Organizer, error) {
	var all struct {
		Items []Organizer `json:"items"`
	}
	if err := c.get(ctx, token, "/api/organizers/tags?page=1&perPage=-1", &all); err != nil {
		return Organizer{}, err
	}
	for _, t := range all.Items {
		if strings.EqualFold(t.Name, name) {
			return t, nil
		}
	}
	var t Organizer
	err := c.do(ctx, token, http.MethodPost, "/api/organizers/tags", map[string]any{"name": name}, &t)
	return t, err
}

// Unmarked takes the checkbox or bullet off the front of an ingredient line.
// Some sites put one there, and the parser takes it for part of the food.
func Unmarked(line string) string {
	return strings.TrimLeftFunc(line, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("▢□☐☑☒◻◽▫▪■•●○◦‣·*\uFE0E\uFE0F", r)
	})
}

// ParseIngredients splits the lines Mealie only has as text into amount, unit
// and food, with Mealie's own parser. Lines it can't place stay as they are.
// It returns how many it split.
func (c *Client) ParseIngredients(ctx context.Context, token, slug string) (int, error) {
	// As maps: whatever this client doesn't know about must survive.
	var r struct {
		Ingredients []map[string]any `json:"recipeIngredient"`
	}
	if err := c.get(ctx, token, "/api/recipes/"+url.PathEscape(slug), &r); err != nil {
		return 0, err
	}
	var lines []string
	var at []int
	for i, in := range r.Ingredients {
		if in["food"] != nil || in["referencedRecipe"] != nil {
			continue
		}
		for _, k := range []string{"originalText", "note", "display"} {
			t, _ := in[k].(string)
			if t = strings.TrimSpace(Unmarked(t)); t != "" {
				lines, at = append(lines, t), append(at, i)
				break
			}
		}
	}
	if len(lines) == 0 {
		return 0, nil
	}
	var parsed []struct {
		Ingredient map[string]any `json:"ingredient"`
	}
	if err := c.do(ctx, token, http.MethodPost, "/api/parser/ingredients", map[string]any{"parser": "nlp", "ingredients": lines}, &parsed); err != nil {
		return 0, err
	}
	if len(parsed) != len(lines) {
		return 0, fmt.Errorf("mealie parsed %d of %d lines", len(parsed), len(lines))
	}
	n := 0
	for k, p := range parsed {
		food, _ := p.Ingredient["food"].(map[string]any)
		name, _ := food["name"].(string)
		if strings.TrimSpace(name) == "" {
			continue
		}
		if unit, ok := p.Ingredient["unit"].(map[string]any); ok {
			if id, _ := unit["id"].(string); id == "" {
				continue // a unit Mealie doesn't have: probably misread
			}
		}
		if id, _ := food["id"].(string); id == "" {
			var made map[string]any
			if err := c.do(ctx, token, http.MethodPost, "/api/foods", map[string]any{"name": name}, &made); err != nil {
				continue
			}
			food = made
		}
		old := r.Ingredients[at[k]]
		for _, f := range []string{"quantity", "unit", "note"} {
			old[f] = p.Ingredient[f]
		}
		old["food"], old["originalText"], old["display"] = food, lines[k], ""
		n++
	}
	if n == 0 {
		return 0, nil
	}
	return n, c.PatchRecipe(ctx, token, slug, map[string]any{"recipeIngredient": r.Ingredients})
}

func (c *Client) get(ctx context.Context, token, path string, out any) error {
	return c.do(ctx, token, http.MethodGet, path, nil, out)
}

func (c *Client) do(ctx context.Context, token, method, path string, in, out any) error {
	short, _, _ := strings.Cut(path, "?")
	if rest, ok := strings.CutPrefix(short, "/api/recipes/"); ok && !strings.HasPrefix(rest, "create/") {
		short = "/api/recipes/…" // errors are logged, and what people eat isn't
	}
	short = method + " " + short
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("mealie %s: %w", short, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return fmt.Errorf("mealie %s: %w", short, err)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return ErrUnauthorized
	case resp.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case resp.StatusCode >= 300:
		return fmt.Errorf("mealie %s: HTTP %d", short, resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("mealie %s: unreadable reply: %w", short, err)
	}
	return nil
}
