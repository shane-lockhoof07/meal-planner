package mealie

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestUnmarked(t *testing.T) {
	for in, want := range map[string]string{
		"▢ Sliced jalapeño peppers": "Sliced jalapeño peppers", "▢ ½ medium white onion": "½ medium white onion",
		" •  2 eggs": "2 eggs", "☐\ufe0f 1 lime": "1 lime", "▢": "", "1 cup rice": "1 cup rice", "~4 cups cabbage": "~4 cups cabbage",
	} {
		if got := Unmarked(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestParserNeverSeesCheckboxes(t *testing.T) {
	var asked []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			fmt.Fprint(w, `{"recipeIngredient":[{"note":"▢ Sliced jalapeño peppers"},{"note":"▢"},{"note":"2 limes"}]}`)
			return
		}
		var in struct{ Ingredients []string }
		json.NewDecoder(r.Body).Decode(&in)
		asked = in.Ingredients
		fmt.Fprint(w, `[{"ingredient":{}},{"ingredient":{}}]`)
	}))
	defer s.Close()
	if _, err := New(s.URL).ParseIngredients(context.Background(), "x", "tacos"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"Sliced jalapeño peppers", "2 limes"}; !slices.Equal(asked, want) {
		t.Fatalf("asked to split %q, want %q", asked, want)
	}
}
