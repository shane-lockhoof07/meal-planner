// Package mealie is the small part of Mealie's API this service uses.
package mealie

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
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
	return &Client{base: strings.TrimRight(baseURL, "/"), http: &http.Client{Timeout: 30 * time.Second}}
}

// Entry is one line of the meal plan. Without a RecipeID it is a note, e.g.
// "Leftovers".
type Entry struct {
	ID          int64   `json:"id"`
	Date        string  `json:"date"` // YYYY-MM-DD
	EndDate     string  `json:"endDate"`
	Type        string  `json:"entryType"` // lunch, dinner, side...
	Title       string  `json:"title"`
	RecipeID    string  `json:"recipeId"`
	RecipeScale float64 `json:"recipeScale"`
}

type Recipe struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Ingredients []Ingredient `json:"recipeIngredient"`
}

type Ingredient struct {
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
	StandardQuantity float64 `json:"standardQuantity"`
	StandardUnit     string  `json:"standardUnit"`
}

type Food struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Label *Label `json:"label"`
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

func (c *Client) get(ctx context.Context, token, path string, out any) error {
	short, _, _ := strings.Cut(path, "?")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return err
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
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("mealie %s: unreadable reply: %w", short, err)
	}
	return nil
}
