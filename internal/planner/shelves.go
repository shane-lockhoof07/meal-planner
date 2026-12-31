package planner

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"meal-planner/internal/grocery"
	"meal-planner/internal/kroger"
	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
	"meal-planner/internal/store"
)

// Aisles and prices come from the shop's own system. They're a help on top of
// the list: when the shop can't be asked, the list is made without what isn't
// known, and what was found before still counts.

const (
	priceLife  = 6 * 24 * time.Hour // a week's list has the week's prices
	shelfWait  = 2 * time.Minute    // for a whole list
	krogerName = "kroger"
)

// shelves looks foods up at the household's shop.
type shelves struct {
	p     *Planner
	shop  store.Shop
	api   *kroger.Client
	known map[string]store.ShelfFind
	until time.Time
	down  bool // it failed: go by what is known
	keep  *plan.FoodRules
}

// SplitKey reads the client ID and secret as they are stored together.
func SplitKey(key string) (id, secret string) {
	id, secret, _ = strings.Cut(key, "\n")
	return id, secret
}

// Kroger is the API with the household's key; nil without one.
func (p *Planner) Kroger(ctx context.Context) (*kroger.Client, error) {
	if on, err := p.connected(ctx, krogerName); err != nil || !on {
		return nil, err
	}
	key, err := p.token(ctx, krogerName)
	if err != nil {
		return nil, err
	}
	id, secret := SplitKey(key)
	return kroger.New(firstNonEmpty(p.KrogerURL, kroger.URL), id, secret), nil
}

// shelves is nil when no shop is set up.
func (p *Planner) shelves(ctx context.Context) (*shelves, error) {
	shop, err := p.Store.Shop(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	api, err := p.Kroger(ctx)
	if err != nil || api == nil {
		return nil, err
	}
	known, err := p.Store.ShelfFinds(ctx, shop.LocationID)
	if err != nil {
		return nil, err
	}
	st, err := p.Settings(ctx)
	if err != nil {
		return nil, err
	}
	return &shelves{keep: p.foodRules(st), p: p, shop: shop, api: api, known: known, until: time.Now().Add(shelfWait)}, nil
}

// suits leaves out products that bring in something that is kept out, by their
// names, and those with what they'd rather avoid if there are others.
func (s *shelves) suits(food string, all []kroger.Product) []kroger.Product {
	out := all
	if s.keep.Blocks(food, "") == nil {
		out = slices.DeleteFunc(slices.Clone(all), func(x kroger.Product) bool { return s.keep.Blocks(x.Name, "") != nil })
	}
	if better := slices.DeleteFunc(slices.Clone(out), func(x kroger.Product) bool { return s.keep.Rathers(x.Name, "") }); len(better) > 0 {
		return better
	}
	return out
}

// find is what the shop has for a food, the best buy for what is needed.
// False: nothing that is surely it, or the shop can't be asked.
func (s *shelves) find(ctx context.Context, food, aisle string, need grocery.Need) (kroger.Product, bool) {
	names := grocery.Lookups(food)
	if len(names) == 0 {
		return kroger.Product{}, false
	}
	key := names[0].Term
	var fitting []kroger.Product
	old, had := s.known[key]
	// Up to v0.5.0 this was one product, chosen less well: look again.
	if had && json.Unmarshal(old.Found, &fitting) != nil {
		had, fitting = false, nil
	}
	if len(fitting) > 0 {
		// By today's rules: a newer version may be stricter.
		all := fitting
		fitting = nil
		for _, n := range names {
			if fitting = grocery.Fitting(n, aisle, all); len(fitting) > 0 {
				break
			}
		}
		had = len(fitting) > 0
	}
	if had && time.Since(old.LookedAt) < priceLife || s.down {
		return grocery.Cheapest(need, s.suits(food, fitting))
	}
	ctx, cancel := context.WithDeadline(ctx, s.until)
	defer cancel()
	now := []kroger.Product{}
	for _, n := range names {
		all, err := s.api.Search(ctx, s.shop.LocationID, n.Term)
		if err != nil {
			s.down = true // one that fails won't be the last
			s.p.Log.Warn("asking the shop for aisles and prices; going on without", "err", err)
			return grocery.Cheapest(need, s.suits(food, fitting))
		}
		if now = append(now, grocery.Fitting(n, aisle, all)...); len(now) > 0 {
			break
		}
	}
	b, err := json.Marshal(now)
	if err == nil {
		s.known[key] = store.ShelfFind{Found: b, LookedAt: time.Now()}
		err = s.p.Store.SaveShelfFind(ctx, s.shop.LocationID, key, b)
	}
	if err != nil {
		s.p.Log.Warn("remembering what the shop has", "err", err)
	}
	return grocery.Cheapest(need, s.suits(food, now))
}

// shelve adds aisles and prices to a list and puts it in the order of a walk
// through the shop. It returns the list, what it costs and for how many items.
func (p *Planner) shelve(ctx context.Context, items []grocery.Item) ([]grocery.Item, int, int, error) {
	s, err := p.shelves(ctx)
	if err != nil || s == nil {
		return items, 0, 0, err
	}
	cents, priced := 0, 0
	for i, it := range items {
		if it.Food == "" {
			continue
		}
		if x, ok := s.find(ctx, it.Food, it.Aisle, it.Need); ok {
			var c int
			items[i], c = it.OnShelf(x)
			cents, priced = cents+c, priced+1
		}
	}
	if ctx.Err() != nil {
		return nil, 0, 0, ctx.Err()
	}
	grocery.Walk(items)
	return items, cents, priced, nil
}

// cost is about what a recipe adds to the week's shopping; 0 when the shop
// doesn't know everything in it.
func (s *shelves) cost(ctx context.Context, j versionJob, r mealie.Recipe) int {
	if s == nil {
		return 0
	}
	total := 0
	week := map[string]bool{}
	for _, b := range j.week {
		week[b.Food] = true
	}
	for _, it := range grocery.Build(time.Time{}, []grocery.Meal{{Scale: 1, Lines: r.Ingredients}}, j.settings.Never()...) {
		if it.Key == "check" || week[it.Key] {
			continue
		}
		x, ok := s.find(ctx, it.Food, it.Aisle, it.Need)
		if it.Food == "" || !ok {
			return 0
		}
		c, _ := grocery.Cost(it.Need, x)
		total += c
	}
	return total
}
