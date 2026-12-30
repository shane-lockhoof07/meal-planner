package gcal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestCalendar(t *testing.T) {
	signIns, granted, revoked := 0, scope, false
	events := map[string]map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			signIns++
			if r.FormValue("client_id") != "id" || r.FormValue("client_secret") != "secret" || revoked {
				http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
				return
			}
			out := map[string]any{"access_token": "tok", "expires_in": 3600, "scope": granted}
			if r.FormValue("code") == "code" && r.FormValue("redirect_uri") == "https://meals/calendar/callback" {
				out["refresh_token"] = "lasting"
			}
			json.NewEncoder(w).Encode(out)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		id, ok := strings.CutPrefix(r.URL.Path, "/calendars/cal@example.com/events")
		id = strings.TrimPrefix(id, "/")
		switch {
		case r.URL.Path == "/calendars" && in["summary"] == "Meal prep":
			w.Write([]byte(`{"id":"cal@example.com"}`))
		case !ok:
			http.Error(w, `{"error":{"code":404}}`, http.StatusNotFound)
		case r.Method == http.MethodGet && id == "":
			w.Write([]byte(`{}`))
		case r.Method == http.MethodPost && events[in["id"].(string)] != nil:
			http.Error(w, "exists", http.StatusConflict)
		case r.Method == http.MethodPost:
			events[in["id"].(string)] = in
		case events[id] == nil:
			http.Error(w, "gone", http.StatusGone)
		case r.Method == http.MethodDelete:
			delete(events, id)
			w.WriteHeader(http.StatusNoContent)
		default:
			json.NewEncoder(w).Encode(events[id])
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	a := App{ID: "id", Secret: "secret", API: srv.URL, TokenURL: srv.URL + "/token"}
	u, err := url.Parse(a.AuthURL("https://meals/calendar/callback", "st"))
	if q := u.Query(); err != nil || u.Host != "accounts.google.com" || q.Get("scope") != scope || q.Get("state") != "st" || q.Has("client_secret") {
		t.Fatal(u, err)
	}
	refresh, err := a.Exchange(ctx, "code", "https://meals/calendar/callback")
	if err != nil || refresh != "lasting" {
		t.Fatal(refresh, err)
	}
	granted = "" // the box wasn't ticked
	if _, err := a.Exchange(ctx, "code", "https://meals/calendar/callback"); !errors.Is(err, ErrRefused) {
		t.Error(err)
	}
	signIns = 0
	c := a.Client(refresh, "old@example.com")
	if err := c.Check(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if id, err := c.MakeCalendar(ctx, "Meal prep"); err != nil || id != "cal@example.com" {
		t.Fatal(id, err)
	}
	if err := c.Check(ctx); err != nil {
		t.Fatal(err)
	}
	e := Event{ID: "abc1", Summary: "Soak", Description: "For lunch", Start: time.Date(2026, 12, 26, 16, 10, 0, 0, time.UTC)}
	if err := c.Create(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err := c.Create(ctx, e); !errors.Is(err, ErrExists) {
		t.Error(err)
	}
	if got, err := c.Get(ctx, "abc1"); err != nil || got.Summary != "Soak" || !got.Start.Equal(e.Start) || got.Gone {
		t.Errorf("%+v %v", got, err)
	}
	if b, _ := json.Marshal(events["abc1"]["reminders"]); string(b) != `{"overrides":[{"method":"popup","minutes":0}],"useDefault":false}` {
		t.Error(string(b))
	}
	for range 2 { // one that is gone already is fine
		if err := c.Delete(ctx, "abc1"); err != nil {
			t.Error(err)
		}
	}
	if _, err := c.Get(ctx, "abc1"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	if signIns != 1 {
		t.Errorf("signed in %d times", signIns)
	}
	revoked = true
	if err := a.Client(refresh, "cal@example.com").Check(ctx); !errors.Is(err, ErrSignedOut) {
		t.Error(err)
	}
}
