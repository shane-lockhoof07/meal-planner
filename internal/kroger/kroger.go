// Package kroger is the small part of Kroger's public API this service uses:
// finding a store, and what a food costs and where it stands there. Smith's
// and Kroger's other names are all in it. Only names of foods are sent.
package kroger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const URL = "https://api.kroger.com"

var (
	ErrUnauthorized = errors.New("kroger refused the client ID and secret, or the app may not use the Products API")
	ErrLimit        = errors.New("kroger takes no more calls today")
)

type Client struct {
	base, id, secret string
	http             *http.Client

	mu      sync.Mutex
	token   string
	expires time.Time
}

func New(baseURL, id, secret string) *Client {
	return &Client{base: strings.TrimRight(baseURL, "/"), id: id, secret: secret, http: &http.Client{Timeout: 15 * time.Second}}
}

type Store struct{ ID, Name, Chain, Address string }

// Product is one thing on the shelf.
type Product struct {
	Name       string
	Categories []string
	Size       string // "16 oz"
	ByWeight   bool   // the price is for a pound
	Cents      int    // what it costs now; 0 = not known
	Aisle      string // "Aisle 35", "Produce"; "" = not known
	InStore    bool
}

// bearer is a token for the app itself: no customer signs in.
func (c *Client) bearer(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.expires) {
		return c.token, nil
	}
	body := url.Values{"grant_type": {"client_credentials"}, "scope": {"product.compact"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/connect/oauth2/token", strings.NewReader(body.Encode()))
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(c.id, c.secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var r struct {
		Token   string `json:"access_token"`
		Expires int    `json:"expires_in"`
	}
	if err := c.send(req, "token", &r); err != nil {
		return "", err
	}
	if r.Token == "" {
		return "", errors.New("kroger sent no token")
	}
	c.token, c.expires = r.Token, time.Now().Add(time.Duration(r.Expires)*time.Second-time.Minute)
	return c.token, nil
}

func (c *Client) get(ctx context.Context, what, path string, q url.Values, out any) error {
	token, err := c.bearer(ctx)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return c.send(req, what, out)
}

// send makes a call. Errors say what for, not which food: they are logged.
func (c *Client) send(req *http.Request, what string, out any) error {
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err // without the address, which has the food in it
		}
		return fmt.Errorf("kroger %s: %w", what, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("kroger %s: %w", what, err)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusBadRequest && what == "token":
		return ErrUnauthorized
	case resp.StatusCode == http.StatusTooManyRequests:
		return ErrLimit
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("kroger %s: HTTP %d", what, resp.StatusCode)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("kroger %s: unreadable reply", what)
	}
	return nil
}

// Stores lists the stores near a zip code, the nearest first.
func (c *Client) Stores(ctx context.Context, zip string) ([]Store, error) {
	return c.stores(ctx, url.Values{"filter.zipCode.near": {zip}, "filter.radiusInMiles": {"15"}, "filter.limit": {"20"}})
}

// Store finds one by its number.
func (c *Client) Store(ctx context.Context, id string) (Store, error) {
	all, err := c.stores(ctx, url.Values{"filter.locationId": {id}})
	if err != nil {
		return Store{}, err
	}
	for _, s := range all {
		if s.ID == id {
			return s, nil
		}
	}
	return Store{}, fmt.Errorf("kroger has no store %s", id)
}

func (c *Client) stores(ctx context.Context, q url.Values) ([]Store, error) {
	var r struct {
		Data []struct {
			ID      string `json:"locationId"`
			Name    string `json:"name"`
			Chain   string `json:"chain"`
			Address struct {
				Line string `json:"addressLine1"`
				City string `json:"city"`
			} `json:"address"`
		} `json:"data"`
	}
	if err := c.get(ctx, "stores", "/v1/locations", q, &r); err != nil {
		return nil, err
	}
	var out []Store
	for _, x := range r.Data {
		out = append(out, Store{x.ID, x.Name, x.Chain, strings.Trim(x.Address.Line+", "+x.Address.City, ", ")})
	}
	return out, nil
}

// Search looks for a food at a store.
func (c *Client) Search(ctx context.Context, store, food string) ([]Product, error) {
	words := strings.Fields(food)
	term := strings.Join(words[:min(8, len(words))], " ") // it takes no more
	if len(term) < 3 {
		return nil, nil // nor less
	}
	var r struct {
		Data []struct {
			Description string   `json:"description"`
			Categories  []string `json:"categories"`
			Aisles      []struct {
				Number      string `json:"number"`
				Description string `json:"description"`
			} `json:"aisleLocations"`
			Items []struct {
				Size   string `json:"size"`
				SoldBy string `json:"soldBy"`
				Price  struct {
					Regular float64 `json:"regular"`
					Promo   float64 `json:"promo"`
				} `json:"price"`
				Fulfillment struct {
					InStore bool `json:"instore"`
				} `json:"fulfillment"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := c.get(ctx, "products", "/v1/products", url.Values{"filter.term": {term}, "filter.locationId": {store}, "filter.limit": {"30"}}, &r); err != nil {
		return nil, err
	}
	var out []Product
	for _, x := range r.Data {
		p := Product{Name: x.Description, Categories: x.Categories}
		if len(x.Aisles) > 0 {
			p.Aisle = aisle(x.Aisles[0].Number, x.Aisles[0].Description)
		}
		if len(x.Items) > 0 {
			i := x.Items[0]
			price := i.Price.Regular
			if i.Price.Promo > 0 && i.Price.Promo < price {
				price = i.Price.Promo
			}
			p.Size, p.ByWeight, p.InStore = i.Size, strings.EqualFold(i.SoldBy, "weight"), i.Fulfillment.InStore
			p.Cents = int(math.Round(price * 100))
		}
		out = append(out, p)
	}
	return out, nil
}

// aisle writes one the same way however the store does: "AISLE 7" and "7" are
// "Aisle 7", "PRODUCE" is "Produce".
func aisle(number, description string) string {
	d := strings.Join(strings.Fields(strings.ToLower(description)), " ")
	if d == "" || d == number {
		if number == "" {
			return ""
		}
		return "Aisle " + number
	}
	return strings.ToUpper(d[:1]) + d[1:]
}
