package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"meal-planner/internal/mealie"
	"meal-planner/internal/planner"
)

func TestTheDashboardsWeek(t *testing.T) {
	s := setup(t)
	s.plan[1] = mealie.Entry{ID: 1, Date: "2026-12-17", Type: "dinner", RecipeID: "a", RecipeScale: 2}
	s.plan[2] = mealie.Entry{ID: 2, Date: "2026-12-18", Type: "lunch", Title: "Leftovers", Text: "From Thursday's dinner."}
	s.plan[3] = mealie.Entry{ID: 3, Date: "2026-12-18", Type: "side", Title: "Sides", Text: "<p>Rice</p><p>Salad</p>"}
	token := NewToken()
	if err := s.h.Store.SetReader(context.Background(), "ha", HashToken(token)); err != nil {
		t.Fatal(err)
	}
	b := &browser{s: s}
	get := func(path string, out any) int {
		code, body, _ := b.do("GET", path, nil, "Authorization", "Bearer "+token)
		if code == http.StatusOK {
			if err := json.Unmarshal([]byte(body), out); err != nil {
				t.Fatal(err, body)
			}
		}
		return code
	}
	for _, path := range []string{"/api/week", "/api/recipe/a"} {
		if code, _, _ := b.do("GET", path, nil); code != http.StatusUnauthorized {
			t.Errorf("%s without a token: %d", path, code)
		}
	}
	// A swap for that dinner only.
	cook := s.signIn()
	s.withModel(`{"content":"{\"answer\":\"Trout.\",\"changes\":[{\"action\":\"replace\",\"line\":1,\"quantity\":2,\"unit\":\"\",\"food\":\"trout\",\"note\":\"\",\"why\":\"\"}],\"steps\":[]}"}`)
	cook.do("POST", "/cook/2026-12-17/dinner", url.Values{"do": {"ask"}, "text": {"no cod"}})
	s.h.Wait()
	cook.do("POST", "/cook/2026-12-17/dinner", url.Values{"do": {"use"}, "turn": {"1"}})

	var w planner.Board
	if code := get("/api/week?date=2026-12-18", &w); code != http.StatusOK || w.Start != "2026-12-13" || len(w.Meals) != 3 {
		t.Fatalf("%d %+v", code, w)
	}
	byType := map[string]planner.BoardMeal{}
	for _, m := range w.Meals {
		byType[m.Type] = m
	}
	if m := byType["dinner"]; m.Name != "Dish <a>" || m.Serves != "serves 8" || m.Cook != "/open/cook/2026-12-17/dinner" || len(m.Swaps) != 1 || m.Swaps[0] != "trout instead of cod" {
		t.Errorf("%+v", m)
	}
	if m := byType["lunch"]; m.From == nil || m.From.RecipeID != "a" || m.Cook != "" {
		t.Errorf("%+v", m)
	}
	if m := byType["side"]; m.Text != "Rice\nSalad" {
		t.Errorf("%+v", m)
	}
	if code, body, _ := b.do("GET", strings.ReplaceAll(byType["dinner"].Picture, "&amp;", "&"), nil); code != http.StatusOK || body != "a picture" {
		t.Error("the picture's link:", code)
	}
	for _, d := range []string{"x", "2031-01-01"} {
		if code := get("/api/week?date="+d, nil); code != http.StatusBadRequest {
			t.Error(d, code)
		}
	}
	var r planner.BoardRecipe
	if get("/api/recipe/a?date=2026-12-17&meal=dinner", &r); len(r.Lines) != 1 || r.Lines[0].Text != "2 trout" || len(r.Swaps) != 1 {
		t.Errorf("%+v", r)
	}
	if get("/api/recipe/a", &r); r.Lines[0].Text != "1 cod" {
		t.Errorf("%+v", r)
	}
}
