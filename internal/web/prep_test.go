package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"meal-planner/internal/mealie"
)

func TestStartAhead(t *testing.T) {
	s := setup(t)
	s.plan[1] = mealie.Entry{ID: 1, Date: "2026-12-22", Type: "dinner", RecipeID: "a", RecipeScale: 1}
	b := s.signIn()
	form := func(what, hours string) url.Values {
		return url.Values{"what": {what, ""}, "hours": {hours, ""}, "week": {"2026-12-20"}}
	}
	if code, body, _ := b.do("GET", "/prep/a?week=2026-12-20", nil); code != http.StatusOK || !strings.Contains(body, "Dish &lt;a&gt;: start ahead") {
		t.Fatal(code, body)
	}
	for _, hours := range []string{"", "0", "-1", "73", "NaN", "soon"} {
		if code, body, _ := b.do("POST", "/prep/a", form("Soak the <beans>", hours)); code != http.StatusBadRequest || !strings.Contains(body, "Soak the &lt;beans&gt;") {
			t.Errorf("%q: %d", hours, code)
		}
	}
	if code, _, h := b.do("POST", "/prep/a", form("Soak the <beans>", "1.5")); code != http.StatusSeeOther || h.Get("Location") != "/week/2026-12-20?m=prep" {
		t.Fatal(code, h)
	}
	if _, body, _ := b.do("GET", "/week/2026-12-20", nil); !strings.Contains(body, "Soak the &lt;beans&gt;") {
		t.Error("not on the week's page")
	}
	if _, body, _ := b.do("GET", "/prep/a", nil); !strings.Contains(body, "Somebody here wrote this down") || !strings.Contains(body, `value="1.5"`) {
		t.Error(body)
	}
	if _, body, _ := b.do("GET", "/week/2026-12-20/tue-dinner", nil); !strings.Contains(body, `href="/prep/a?week=2026-12-20"`) {
		t.Error("no way there from the meal's page")
	}
	if code, _, _ := (&browser{s: s}).do("GET", "/prep/a", nil); code != http.StatusSeeOther {
		t.Error("open without signing in")
	}
}
