package kroger

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearch(t *testing.T) {
	tokens, status := 0, http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/connect/oauth2/token" {
			tokens++
			id, secret, _ := r.BasicAuth()
			if r.ParseForm(); id != "id" || secret != "secret" || r.PostForm.Get("grant_type") != "client_credentials" || r.PostForm.Get("scope") != "product.compact" {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			w.Write([]byte(`{"access_token": "t", "expires_in": 1800}`))
			return
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		if q := r.URL.Query(); r.Header.Get("Authorization") != "Bearer t" || q.Get("filter.locationId") != "70600001" || len(strings.Fields(q.Get("filter.term"))) > 8 {
			http.Error(w, "no", http.StatusBadRequest)
			return
		}
		w.Write([]byte(`{"data": [
			{"description": "Kroger 2% Reduced Fat Milk", "categories": ["Dairy"], "aisleLocations": [{"number": "35", "description": "AISLE 35"}],
			 "items": [{"size": "1 gal", "soldBy": "UNIT", "price": {"regular": 1.99, "promo": 1.59}, "fulfillment": {"instore": true}}]},
			{"description": "Bananas", "aisleLocations": [{"number": "900", "description": "PRODUCE"}],
			 "items": [{"size": "1 lb", "soldBy": "WEIGHT", "price": {"regular": 0.59, "promo": 0}}]},
			{"description": "Nothing known"}]}`))
	}))
	defer srv.Close()
	ctx := context.Background()
	c := New(srv.URL, "id", "secret")
	got, err := c.Search(ctx, "70600001", "one two three four five six seven eight nine")
	if err != nil || len(got) != 3 {
		t.Fatal(got, err)
	}
	if m := got[0]; m.Aisle != "Aisle 35" || m.Cents != 159 || m.Size != "1 gal" || m.ByWeight || !m.InStore {
		t.Errorf("%+v", m)
	}
	if b := got[1]; b.Aisle != "Produce" || b.Cents != 59 || !b.ByWeight {
		t.Errorf("%+v", b)
	}
	if _, err := c.Search(ctx, "70600001", "milk"); err != nil || tokens != 1 {
		t.Errorf("%d tokens, %v", tokens, err)
	}
	if got, err := c.Search(ctx, "70600001", "ab"); got != nil || err != nil {
		t.Error("asked for something too short")
	}
	status = http.StatusTooManyRequests
	if _, err := c.Search(ctx, "70600001", "milk"); !errors.Is(err, ErrLimit) {
		t.Error(err)
	}
	if _, err := New(srv.URL, "id", "wrong").Search(ctx, "70600001", "milk"); !errors.Is(err, ErrUnauthorized) {
		t.Error(err)
	}
	srv.Close()
	if _, err := c.Search(ctx, "70600001", "saffron"); err == nil || strings.Contains(err.Error(), "saffron") {
		t.Errorf("the food is in the error: %v", err)
	}
}
