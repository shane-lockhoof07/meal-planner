package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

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

func TestCookingInsideADashboard(t *testing.T) {
	s := setup(t)
	s.plan[1] = mealie.Entry{ID: 1, Date: "2026-12-17", Type: "dinner", RecipeID: "a", RecipeScale: 1}
	s.withModel()
	s.h.Planner.CookModel = "small"
	now := s.h.Now()
	path := s.h.Planner.EmbedPath("2026-12-17", "dinner", now)
	b := &browser{s: s} // signed in nowhere
	code, body, h := b.do("GET", path, nil)
	if code != http.StatusOK || !strings.Contains(body, "data-embedded") || strings.Contains(body, "<header>") || strings.Contains(body, `href="/week`) {
		t.Fatal(code, body)
	}
	if h.Get("X-Frame-Options") != "" || !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors http: https:") {
		t.Error("it can't be shown in a dashboard:", h)
	}
	proof := strings.Split(path, "/")[3]
	for _, bad := range []string{
		strings.Replace(path, "dinner", "lunch", 1), strings.Replace(path, "12-17", "12-18", 1),
		strings.Replace(path, proof, "x", 1), strings.Replace(path, "/in/1", "/in/9", 1),
		s.h.Planner.EmbedPath("2026-12-17", "dinner", now.Add(-37*time.Hour)),
	} {
		if code, _, _ := b.do("GET", bad, nil); code != http.StatusForbidden {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code, _, h := b.do("POST", path, url.Values{"csrf": {proof}, "do": {"undo"}}); code != http.StatusSeeOther || !strings.HasPrefix(h.Get("Location"), path) {
		t.Error(code, h)
	}
	if code, _, _ := b.do("POST", path, url.Values{"csrf": {"x"}, "do": {"serves"}, "serves": {"6"}}); code != http.StatusForbidden {
		t.Error("a form from elsewhere:", code)
	}
	if code, _, _ := b.do("POST", path+"/here", url.Values{"csrf": {proof}}); code != http.StatusNoContent {
		t.Error(code)
	}
	s.h.Wait()
	// The proof is for that page and nothing else, and the others stay unframed.
	if code, _, h := b.do("GET", "/cook/2026-12-17/dinner", nil); code != http.StatusSeeOther || h.Get("X-Frame-Options") != "DENY" {
		t.Error(code, h)
	}
	if _, _, h := s.signIn().do("GET", "/cook/2026-12-17/dinner", nil); !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Error(h)
	}
}

func TestFeedbackFromADashboard(t *testing.T) {
	s := setup(t)
	s.plan[1] = mealie.Entry{ID: 1, Date: "2026-12-10", Type: "dinner", RecipeID: "a"}
	s.plan[2] = mealie.Entry{ID: 2, Date: "2026-12-17", Type: "side", RecipeID: "a"}
	s.plan[3] = mealie.Entry{ID: 3, Date: "2026-12-19", Type: "dinner", RecipeID: "a"}
	now := time.Date(2026, 12, 17, 20, 0, 0, 0, time.Local)
	s.h.Now = func() time.Time { return now }
	ctx := context.Background()
	meal := func(date string) planner.BoardMeal {
		t.Helper()
		w, err := s.h.Planner.Board(ctx, date, now)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range w.Meals {
			if m.Date == date {
				return m
			}
		}
		t.Fatal("no meal on", date)
		return planner.BoardMeal{}
	}
	b := &browser{s: s} // signed in nowhere, and on another site
	send := func(path, liked, size string) int {
		code, _, h := b.do("POST", path, url.Values{"liked": {liked}, "size": {size}}, "Origin", "http://dashboard.example")
		if h.Get("Access-Control-Allow-Origin") != "*" {
			t.Error("the dashboard can't read the answer")
		}
		return code
	}
	if m := meal("2026-12-19"); m.Rate != "" || m.Feedback != nil || m.Last != nil {
		t.Errorf("not eaten yet: %+v", m)
	}
	before, side := meal("2026-12-10").Rate, meal("2026-12-17").Rate
	if code := send(before, "yes", "small"); code != http.StatusNoContent {
		t.Fatal(code)
	}
	if m := meal("2026-12-10"); m.Feedback == nil || *m.Feedback != (planner.BoardFeedback{Liked: "yes", Size: "small"}) || m.Last != nil {
		t.Errorf("%+v", m)
	}
	if m := meal("2026-12-17"); m.Feedback != nil || m.Last == nil || *m.Last != (planner.BoardFeedback{Date: "2026-12-10", Liked: "yes", Size: "small"}) {
		t.Errorf("%+v", m)
	}
	// Half of it is fine, a later one replaces it, and nothing takes it back.
	send(side, "no", "")
	if m := meal("2026-12-19"); m.Last == nil || *m.Last != (planner.BoardFeedback{Date: "2026-12-17", Liked: "no"}) {
		t.Errorf("%+v", m.Last)
	}
	send(side, "", "big")
	if m := meal("2026-12-17"); m.Feedback == nil || *m.Feedback != (planner.BoardFeedback{Size: "big"}) {
		t.Errorf("%+v", m.Feedback)
	}
	send(side, "", "")
	if m := meal("2026-12-17"); m.Feedback != nil {
		t.Errorf("%+v", m.Feedback)
	}
	for _, bad := range [][2]string{{"maybe", ""}, {"", "huge"}} {
		if code := send(side, bad[0], bad[1]); code != http.StatusBadRequest {
			t.Error(bad, code)
		}
	}
	for _, bad := range []string{
		strings.Replace(side, "side", "dinner", 1), strings.Replace(side, "12-17", "12-18", 1), strings.Replace(side, "/a/1.", "/a/2.", 1), strings.Replace(side, "/in/1", "/in/9", 1),
		s.h.Planner.FeedbackPath(planner.MealSaid{Date: "2026-12-17", Meal: "side", RecipeID: "a", Made: 1}, now.Add(-37*time.Hour)),
	} {
		if code := send(bad, "yes", ""); code != http.StatusForbidden {
			t.Errorf("%s: %d", bad, code)
		}
	}
}
