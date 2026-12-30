package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"meal-planner/internal/mealie"
)

func TestRecipePages(t *testing.T) {
	s := setup(t)
	b := s.signIn()
	if code, body, _ := b.do("GET", "/recipes?q=dish+b", nil); code != http.StatusOK || strings.Count(body, "<li>") != 1 || !strings.Contains(body, "Dish &lt;b&gt;") {
		t.Error(code, body)
	}
	code, body, _ := b.do("GET", "/recipe/a", nil)
	if code != http.StatusOK || !strings.Contains(body, "1 cod") || !strings.Contains(body, `value="2026-12-20/mon-dinner"`) || strings.Contains(body, "Thu Dec 17") || strings.Contains(body, "Undo the last edit") || !strings.Contains(body, "https://mealie/g/home/r/a") {
		t.Error(code, body)
	}
	if code, _, h := b.do("POST", "/recipe/a", url.Values{"when": {"2026-12-20/mon-dinner"}}); code != http.StatusSeeOther || h.Get("Location") != "/week/2026-12-20?m=swapped" || len(s.plan) == 0 {
		t.Error(code, h, s.plan)
	}
	for _, when := range []string{"", "2026-12-20/mon-lunch", "2026-12-06/mon-dinner", "x/mon-dinner"} {
		if code, _, _ := b.do("POST", "/recipe/a", url.Values{"when": {when}}); code != http.StatusBadRequest {
			t.Errorf("%q: %d", when, code)
		}
	}
	// What was typed stays when it can't be saved.
	form := url.Values{"name": {"Mine"}, "ingredients": {"1 cod <raw>"}, "steps": {"Fry."}, "rev": {"old"}}
	if code, body, _ := b.do("POST", "/recipe/a/edit", form); code != http.StatusConflict || !strings.Contains(body, "1 cod &lt;raw&gt;") {
		t.Error(code, body)
	}
	form.Set("steps", " ")
	if code, body, _ := b.do("POST", "/recipe/a/edit", form); code != http.StatusBadRequest || !strings.Contains(body, "can&#39;t be empty") {
		t.Error(code, body)
	}
}

func TestPictures(t *testing.T) {
	s := setup(t)
	out := &browser{s: s}
	link := s.h.Planner.PicturePath(mealie.Recipe{ID: "a", Image: "1"}, false)
	u, _ := url.Parse(link)
	k := u.Query().Get("k")
	for path, want := range map[string]int{"/picture/a": http.StatusSeeOther, link: http.StatusOK, "/picture/b?k=" + k: http.StatusSeeOther, "/picture/a?k=x": http.StatusSeeOther} {
		if code, _, _ := out.do("GET", path, nil); code != want {
			t.Errorf("%s: %d", path, code)
		}
	}
	code, body, h := s.signIn().do("GET", "/picture/a?v=1", nil)
	if code != http.StatusOK || body != "a picture" || h.Get("Content-Type") != "image/webp" || !strings.Contains(h.Get("Cache-Control"), "private") {
		t.Error(code, body, h)
	}
}
