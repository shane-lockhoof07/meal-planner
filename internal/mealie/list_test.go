package mealie

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRecipesAreListedInOrder(t *testing.T) {
	bad := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		if page == bad {
			http.Error(w, "no", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"total_pages": 7, "items": []Recipe{{ID: page + "a"}, {ID: page + "b"}}})
	}))
	defer srv.Close()
	all, err := New(srv.URL).Recipes(context.Background(), "x")
	if err != nil || len(all) != 14 {
		t.Fatal(len(all), err)
	}
	for i, r := range all {
		if want := fmt.Sprintf("%d%c", i/2+1, "ab"[i%2]); r.ID != want {
			t.Errorf("%d: %s, not %s", i, r.ID, want)
		}
	}
	for _, bad = range []string{"1", "4", "7"} {
		if all, err := New(srv.URL).Recipes(context.Background(), "x"); err == nil || all != nil {
			t.Errorf("without page %s: %d recipes", bad, len(all))
		}
	}
}
