package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestConnectCalendar(t *testing.T) {
	s := setup(t)
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Write([]byte(`{"access_token":"tok","refresh_token":"r","expires_in":3600,"scope":"https://www.googleapis.com/auth/calendar.app.created"}`))
			return
		}
		w.Write([]byte(`{"id":"cal"}`))
	}))
	defer google.Close()
	p := s.h.Planner
	p.GoogleURL, p.WebLink = google.URL, "https://host/meals"
	a, b := s.signIn(), s.signIn()
	if _, body, _ := a.do("GET", "/settings", nil); strings.Contains(body, "Google Calendar") {
		t.Error("offered without a Google app")
	}
	if err := p.SetGoogleApp(context.Background(), "id", "secret"); err != nil {
		t.Fatal(err)
	}
	if _, body, _ := a.do("GET", "/settings", nil); !strings.Contains(body, `href="/calendar/connect"`) {
		t.Error("not offered")
	}
	start := func() string {
		code, _, h := a.do("GET", "/calendar/connect", nil)
		u, err := url.Parse(h.Get("Location"))
		if code != http.StatusSeeOther || err != nil || u.Host != "accounts.google.com" || u.Query().Get("redirect_uri") != "https://host/meals/calendar/callback" {
			t.Fatal(code, h)
		}
		return u.Query().Get("state")
	}
	finish := func(x *browser, state, code, want string) {
		t.Helper()
		if _, _, h := x.do("GET", "/calendar/finish?"+url.Values{"state": {state}, "code": {code}}.Encode(), nil); h.Get("Location") != want {
			t.Errorf("%s, not %s", h.Get("Location"), want)
		}
	}
	finish(a, "made-up", "c", "/settings?e=calendar-old")
	finish(b, start(), "c", "/settings?e=calendar-old") // another session's
	finish(a, start(), "", "/settings?e=calendar-refused")
	state := start()
	// Back from Google there is no cookie, and whatever it says is only text.
	if code, body, _ := (&browser{s: s}).do("GET", `/calendar/callback?state=`+state+`&code=%22%3E%3Cscript%3E`, nil); code != http.StatusOK || strings.Contains(body, "<script") || !strings.Contains(body, "/calendar/finish?") {
		t.Error(code, body)
	}
	finish(a, state, "c", "/settings?m=calendar")
	finish(a, state, "c", "/settings?e=calendar-old") // once
	if _, body, _ := a.do("GET", "/settings", nil); !strings.Contains(body, "Connected by Ann") {
		t.Error("not connected")
	}
	if code, _, h := a.do("POST", "/calendar", url.Values{"do": {"test"}}); code != http.StatusSeeOther || h.Get("Location") != "/settings?m=calendar-test" {
		t.Error(code, h)
	}
	if _, _, h := a.do("POST", "/calendar", url.Values{"do": {"disconnect"}}); h.Get("Location") != "/settings?m=disconnected" {
		t.Error(h)
	}
	if v, err := p.CalendarStatus(context.Background()); err != nil || v.Connected {
		t.Error(v, err)
	}
}
