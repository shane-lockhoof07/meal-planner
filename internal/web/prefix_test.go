package web

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrefix(t *testing.T) {
	h := &Handler{Prefix: "/meal-planner", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	m := http.NewServeMux()
	h.Register(m)
	srv := h.Strip(m)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	for _, path := range []string{"/meal-planner/login", "/login"} {
		w := get(path)
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, `action="/meal-planner/login"`) || !strings.Contains(body, `href="/meal-planner/app.css"`) {
			t.Fatalf("%s: %d\n%s", path, w.Code, body)
		}
		if strings.Contains(body, `href="/app.css"`) {
			t.Fatalf("%s: a link without the prefix", path)
		}
	}
	if w := get("/meal-planner"); w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/meal-planner/" {
		t.Fatalf("bare prefix: %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := get("/meal-planner/"); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/meal-planner/login" {
		t.Fatalf("signed out: %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := get("/meal-planner/app.css"); w.Code != 200 {
		t.Fatalf("css: %d", w.Code)
	}
	if w := get("/meal-plannerx/login"); w.Code != http.StatusNotFound {
		t.Fatalf("lookalike prefix: %d", w.Code)
	}
}

func TestPrefixInTheRefresh(t *testing.T) {
	for _, prefix := range []string{"", "/meal-planner"} {
		h := &Handler{Prefix: prefix, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		w := httptest.NewRecorder()
		h.render(w, http.StatusOK, "week", page{Refresh: 5, Week: "2026-12-20", Changing: true})
		if want := `content="5;url=` + prefix + `/week/2026-12-20#change"`; !strings.Contains(w.Body.String(), want) {
			t.Errorf("no %s in\n%s", want, w.Body.String()[:400])
		}
	}
}
