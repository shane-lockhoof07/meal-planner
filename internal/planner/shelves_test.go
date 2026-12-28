package planner

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"meal-planner/internal/store"
)

func TestAislesAndPrices(t *testing.T) {
	f, l := withList(t)
	ctx := context.Background()
	l.foods = map[string]float64{"onion": 1, "carrot": 1, "olive oil": 1, "unheard of": 1}
	asked, down := 0, false
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down {
			http.Error(w, "no", http.StatusBadGateway)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/token") {
			w.Write([]byte(`{"access_token": "t", "expires_in": 1800}`))
			return
		}
		asked++
		term := r.URL.Query().Get("filter.term")
		if term == "unheard of" {
			w.Write([]byte(`{"data": []}`))
			return
		}
		n := map[string]int{"onion": 9, "carrot": 3, "potato": 5}[term]
		fmt.Fprintf(w, `{"data": [{"description": "Kroger %s", "categories": ["Produce"], "aisleLocations": [{"number": "%d"}],
			"items": [{"size": "1 each", "price": {"regular": 0.75}, "fulfillment": {"instore": true}}]}]}`, term, n)
	}))
	t.Cleanup(shop.Close)
	f.p.KrogerURL = shop.URL
	run(t, f) // no shop yet: a plain list
	if l.task("Onions, 2") == nil || asked != 0 {
		t.Fatalf("%v", l.tasks)
	}
	sealed, _ := f.p.Keys.Seal(ConnectionContext("kroger"), "id\nsecret")
	if err := f.p.Store.SetConnection(ctx, "kroger", sealed); err != nil {
		t.Fatal(err)
	}
	if err := f.p.Store.SetShop(ctx, store.Shop{LocationID: "70600001", Name: "Smith's"}); err != nil {
		t.Fatal(err)
	}
	r := run(t, f)
	onion := l.task("Aisle 9 · Onions, 2")
	if onion == nil || r.Updated != 2 || r.LeftAlone != 0 || r.Cents != 300 || r.Priced != 2 || !strings.Contains(onion["description"].(string), "About $1.50 at Smith&#39;s: Kroger onion, 1 each (2 of them)") {
		t.Fatalf("%+v %v", r, l.tasks)
	}
	if asked != 3 { // what is only checked at home isn't looked up
		t.Errorf("asked %d times", asked)
	}
	// Asked once a week, not at every update.
	if r := run(t, f); r.Updated+r.Created+r.Removed != 0 || asked != 3 {
		t.Errorf("%+v, asked %d times", r, asked)
	}
	// The shop is down: what is known stays, and the new item comes without.
	down = true
	l.foods["potato"] = 1
	if r := run(t, f); r.Created != 1 || r.Updated != 0 || l.task("Potatoes, 2") == nil || l.task("Aisle 9 · Onions, 2") == nil {
		t.Errorf("%+v %v", r, l.tasks)
	}
}

// A price looked up for the model is remembered for the list too, so it has to
// be of the same thing.
func TestPricesForVersions(t *testing.T) {
	f, h := versioning(t)
	ctx := context.Background()
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/token") {
			w.Write([]byte(`{"access_token": "t", "expires_in": 1800}`))
			return
		}
		term := r.URL.Query().Get("filter.term")
		item := `{"description": "%s", "categories": ["%s"], "items": [{"size": "1 each", "price": {"regular": %s}, "fulfillment": {"instore": true}}]}`
		fmt.Fprintf(w, `{"data": [`+item+`,`+item+`]}`, term, "Canned", "0.50", "Fresh "+term, "Produce", "2.00")
	}))
	t.Cleanup(shop.Close)
	f.p.KrogerURL = shop.URL
	sealed, _ := f.p.Keys.Seal(ConnectionContext("kroger"), "id\nsecret")
	if err := f.p.Store.SetConnection(ctx, "kroger", sealed); err != nil {
		t.Fatal(err)
	}
	if err := f.p.Store.SetShop(ctx, store.Shop{LocationID: "70600001", Name: "Smith's"}); err != nil {
		t.Fatal(err)
	}
	if n, err := f.p.MakeVersions(ctx, aWeek, "mon-dinner", Simpler); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if !strings.Contains(h.prompt, "carrot [only this recipe needs it, about $2.00 a pack]") {
		t.Error(h.prompt)
	}
	finds, err := f.p.Store.ShelfFinds(ctx, "70600001")
	if err != nil || !strings.Contains(string(finds["carrot"].Found), "Fresh carrot") {
		t.Errorf("%s %v", finds["carrot"].Found, err)
	}
	all, _ := f.p.Store.Versions(ctx)
	if x, err := f.p.Version(ctx, all[0].ID); err != nil || x.Cost == "" || x.CostWas == "" {
		t.Errorf("%q %q %v", x.Cost, x.CostWas, err)
	}
}
