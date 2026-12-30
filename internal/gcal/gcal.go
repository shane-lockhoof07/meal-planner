// Package gcal is the small part of Google Calendar this service uses: one
// calendar it made itself, in the account of whoever connected it. The access
// asked for (calendar.app.created) covers only calendars made by this Google
// app, so nobody's own calendars can be read.
package gcal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	authURL = "https://accounts.google.com/o/oauth2/v2/auth"
	scope   = "https://www.googleapis.com/auth/calendar.app.created"
)

var (
	ErrNotFound  = errors.New("google calendar: not found")
	ErrExists    = errors.New("google calendar: there is an event with that id")
	ErrSignedOut = errors.New("google calendar: signed out; connect it again")
	ErrRefused   = errors.New("google calendar: not all of the access was given")
)

// App is an OAuth client, and where Google is (for tests).
type App struct {
	ID, Secret    string
	API, TokenURL string
}

func NewApp(id, secret string) App {
	return App{ID: id, Secret: secret, API: "https://www.googleapis.com/calendar/v3", TokenURL: "https://oauth2.googleapis.com/token"}
}

// AuthURL is Google's page that asks somebody for the access.
func (a App) AuthURL(callback, state string) string {
	return authURL + "?" + url.Values{"response_type": {"code"}, "client_id": {a.ID}, "scope": {scope}, "redirect_uri": {callback}, "state": {state},
		// Without both, Google gives a lasting sign-in only the first time ever.
		"access_type": {"offline"}, "prompt": {"consent"}}.Encode()
}

type tokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Seconds int    `json:"expires_in"`
	Scope   string `json:"scope"`
}

func (a App) token(ctx context.Context, form url.Values) (tokens, error) {
	form.Set("client_id", a.ID)
	form.Set("client_secret", a.Secret)
	var t tokens
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return t, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := send(req, "sign-in", &t); err != nil {
		return t, err
	}
	if t.Access == "" {
		return t, errors.New("google calendar sign-in: no token in the reply")
	}
	return t, nil
}

// Exchange turns the code Google sent back into a lasting sign-in.
func (a App) Exchange(ctx context.Context, code, callback string) (refresh string, err error) {
	t, err := a.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {callback}})
	if err != nil {
		return "", err
	}
	// Google's page has a tick box for the access.
	if t.Refresh == "" || !strings.Contains(" "+t.Scope+" ", " "+scope+" ") {
		return "", ErrRefused
	}
	return t.Refresh, nil
}

// Client writes to one calendar with somebody's sign-in.
type Client struct {
	app      App
	refresh  string
	calendar string

	mu      sync.Mutex
	token   string
	expires time.Time
}

func (a App) Client(refresh, calendar string) *Client {
	a.API = strings.TrimRight(a.API, "/")
	return &Client{app: a, refresh: refresh, calendar: calendar}
}

var client = &http.Client{Timeout: 20 * time.Second}

// Event is something to do at a moment.
type Event struct {
	ID          string
	Summary     string
	Description string
	Start       time.Time
	Gone        bool // somebody deleted it
}

type wire struct {
	ID          string         `json:"id,omitempty"`
	Status      string         `json:"status,omitempty"`
	Summary     string         `json:"summary"`
	Description string         `json:"description"`
	Start       when           `json:"start"`
	End         when           `json:"end"`
	Reminders   map[string]any `json:"reminders,omitempty"`
}

type when struct {
	DateTime string `json:"dateTime,omitempty"`
}

const lasts = 15 * time.Minute

// The alert is at the moment itself. It is for whoever connected the calendar:
// in Google, others it's shared with set their own.
func (e Event) wire() wire {
	return wire{ID: e.ID, Status: "confirmed", Summary: e.Summary, Description: e.Description,
		Start: when{e.Start.Format(time.RFC3339)}, End: when{e.Start.Add(lasts).Format(time.RFC3339)},
		Reminders: map[string]any{"useDefault": false,
			"overrides": []any{map[string]any{"method": "popup", "minutes": 0}}}}
}

func (c *Client) events() string {
	return "/calendars/" + url.PathEscape(c.calendar) + "/events"
}

// Check reports whether the calendar is still there: ErrNotFound if not.
func (c *Client) Check(ctx context.Context) error {
	if c.calendar == "" {
		return ErrNotFound
	}
	return c.do(ctx, http.MethodGet, c.events()+"?maxResults=1", nil, nil)
}

// MakeCalendar makes a new calendar, uses it from then on, and returns its id.
func (c *Client) MakeCalendar(ctx context.Context, name string) (string, error) {
	var r struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, http.MethodPost, "/calendars", map[string]string{"summary": name}, &r); err != nil {
		return "", err
	}
	if r.ID == "" {
		return "", errors.New("google calendar: no id for the new calendar")
	}
	c.calendar = r.ID
	return r.ID, nil
}

// Create makes an event with an id of the caller's (a-v and 0-9), so that a
// lost reply doesn't make it twice.
func (c *Client) Create(ctx context.Context, e Event) error {
	return c.do(ctx, http.MethodPost, c.events(), e.wire(), nil)
}

// Put replaces an event, and brings back a deleted one.
func (c *Client) Put(ctx context.Context, e Event) error {
	return c.do(ctx, http.MethodPut, c.events()+"/"+url.PathEscape(e.ID), e.wire(), nil)
}

func (c *Client) Get(ctx context.Context, id string) (Event, error) {
	var w wire
	if err := c.do(ctx, http.MethodGet, c.events()+"/"+url.PathEscape(id), nil, &w); err != nil {
		return Event{}, err
	}
	at, _ := time.Parse(time.RFC3339, w.Start.DateTime) // zero for one that was made a whole day
	return Event{w.ID, w.Summary, w.Description, at, w.Status == "cancelled"}, nil
}

// Delete removes an event; one that is gone already is fine.
func (c *Client) Delete(ctx context.Context, id string) error {
	err := c.do(ctx, http.MethodDelete, c.events()+"/"+url.PathEscape(id), nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// bearer gets an access token, which lasts an hour.
func (c *Client) bearer(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if c.token != "" && now.Before(c.expires) {
		return c.token, nil
	}
	t, err := c.app.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c.refresh}})
	if err != nil {
		return "", err
	}
	c.token, c.expires = t.Access, now.Add(time.Duration(t.Seconds)*time.Second-time.Minute)
	return c.token, nil
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	token, err := c.bearer(ctx)
	if err != nil {
		return err
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.app.API+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	return send(req, method, out)
}

// send keeps the address out of errors: it names the calendar.
func send(req *http.Request, what string, out any) error {
	resp, err := client.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return fmt.Errorf("google calendar %s: %w", what, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("google calendar %s: %w", what, err)
	}
	var problem struct {
		Error any `json:"error"` // a word when signing in, an object otherwise
	}
	if resp.StatusCode >= 300 {
		_ = json.Unmarshal(raw, &problem)
	}
	switch {
	case problem.Error == "invalid_grant":
		return ErrSignedOut
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return ErrNotFound
	case resp.StatusCode == http.StatusConflict:
		return ErrExists
	case resp.StatusCode >= 300:
		return fmt.Errorf("google calendar %s: HTTP %d", what, resp.StatusCode)
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("google calendar %s: unreadable reply: %w", what, err)
	}
	return nil
}
