package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"meal-planner/internal/mealie"
)

func TestCooking(t *testing.T) {
	s := setup(t)
	const dinner = "/cook/2026-12-18/dinner"
	s.plan[1] = mealie.Entry{ID: 1, Date: "2026-12-18", Type: "dinner", RecipeID: "a", RecipeScale: 2}
	s.plan[2] = mealie.Entry{ID: 2, Date: "2026-12-18", Type: "lunch", Title: "Leftovers"}
	b := &browser{s: s}
	if code, _, h := b.do("GET", dinner, nil); code != http.StatusSeeOther || h.Get("Location") != "/login" {
		t.Error("open without signing in:", code)
	}
	b = s.signIn()
	if _, _, h := b.do("GET", "/cook", nil); h.Get("Location") != dinner {
		t.Error("next is", h.Get("Location"))
	}
	for _, path := range []string{"/cook/2026-12-18/lunch", "/cook/2026-12-18/supper", "/cook/nonsense/dinner", "/cook/2026-12-19/dinner"} {
		if code, _, _ := b.do("GET", path, nil); code != http.StatusNotFound {
			t.Errorf("%s: %d", path, code)
		}
	}
	code, body, h := b.do("GET", dinner, nil)
	if code != http.StatusOK || !strings.Contains(body, "serves 8") || !strings.Contains(body, "2 cod") || strings.Contains(body, "Dish <a>") || !strings.Contains(h.Get("Content-Security-Policy"), "script-src 'self';") {
		t.Fatal(code, body)
	}
	if strings.Contains(body, "Don't have it") {
		t.Error("it offers to ask, and there is no model")
	}
	answer, _ := json.Marshal(map[string]any{"content": `{"answer":"Use <b>trout</b>.","changes":[{"action":"replace","line":1,"quantity":2,"unit":"","food":"trout","note":"","why":"Much the same."}],"steps":[]}`})
	s.withModel(string(answer))
	do := func(form url.Values) string {
		form.Set("recipe", "a")
		_, _, h := b.do("POST", dinner, form)
		return h.Get("Location")
	}
	if l := do(url.Values{"do": {"ask"}, "text": {"no cod here"}, "step": {"0"}}); l != dinner {
		t.Fatal(l)
	}
	s.h.Wait()
	if _, body, _ = b.do("GET", dinner, nil); !strings.Contains(body, "no cod here") || !strings.Contains(body, "Use trout .") || !strings.Contains(body, "trout instead of cod") || strings.Contains(body, "data-waiting") {
		t.Fatal(body)
	}
	do(url.Values{"do": {"use"}, "turn": {"1"}})
	do(url.Values{"do": {"use"}, "turn": {"1"}}) // tapped twice
	if _, body, _ = b.do("GET", dinner, nil); !strings.Contains(body, `class="fresh">2 trout`) || !strings.Contains(body, "with trout") {
		t.Error(body)
	}
	// Tonight only: the same recipe another time is as it was.
	if _, body, _ = b.do("GET", "/cook/recipe/a", nil); !strings.Contains(body, "1 cod") || strings.Contains(body, "trout") {
		t.Error("the swap is in the recipe itself")
	}
	if do(url.Values{"do": {"undo"}}); s.plan[1].RecipeID != "a" {
		t.Error("the plan changed")
	}
	if _, body, _ = b.do("GET", dinner, nil); strings.Contains(body, `class="fresh"`) {
		t.Error("undone, and it's still there")
	}
	// The model is gone: that is said, and the page works.
	do(url.Values{"do": {"ask"}, "text": {"still there?"}})
	s.h.Wait()
	if _, body, _ = b.do("GET", dinner, nil); !strings.Contains(body, "turn said failed") {
		t.Error("nothing says that there is no answer")
	}
	s.plan[1] = mealie.Entry{ID: 1, Date: "2026-12-18", Type: "dinner", RecipeID: "b"}
	if l := do(url.Values{"do": {"undo"}}); !strings.HasSuffix(l, "?e=changed") {
		t.Error("another recipe is planned:", l)
	}
	b.do("POST", "/cook/recipe/a", url.Values{"do": {"serves"}, "serves": {"6"}})
	if _, body, _ = b.do("GET", "/cook/recipe/a", nil); !strings.Contains(body, "serves 6") || !strings.Contains(body, "1 1/2 cod") {
		t.Error(body)
	}
}

func TestLinksFromElsewhere(t *testing.T) {
	s := setup(t)
	s.h.Prefix = "/meals"
	b := &browser{s: s}
	if code, body, _ := b.do("GET", "/open/cook/2026-12-18/dinner", nil); code != http.StatusOK || !strings.Contains(body, `url=/meals/cook/2026-12-18/dinner"`) {
		t.Error(code, body)
	}
	for _, x := range []string{"//evil.example", "settings", "cook/a/b/c", "cook/%22%3E/x", "logout"} {
		if code, body, _ := b.do("GET", "/open/"+x, nil); code == http.StatusOK {
			t.Error(x, body)
		}
	}
}

func TestAnOpenPageKeepsTheModelLoaded(t *testing.T) {
	s := setup(t)
	s.plan[1] = mealie.Entry{ID: 1, Date: "2026-12-17", Type: "dinner", RecipeID: "a", RecipeScale: 1}
	s.withModel()
	b := s.signIn()
	const form = `action="/cook" id="here"`
	if _, body, _ := b.do("GET", "/cook/2026-12-17/dinner", nil); strings.Contains(body, form) {
		t.Error("there is nothing to keep loaded")
	}
	s.h.Planner.CookModel = "small"
	if _, body, _ := b.do("GET", "/cook/2026-12-17/dinner", nil); !strings.Contains(body, form) {
		t.Error("the page can't say that it's open")
	}
	if code, _, _ := b.do("POST", "/cook", url.Values{}); code != http.StatusNoContent {
		t.Error(code)
	}
	s.h.Wait()
}
