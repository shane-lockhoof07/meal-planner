// Package vikunja is the small part of Vikunja's REST API this service uses.
// Every call carries the household's API token, so Vikunja's permissions
// apply: the service can only touch what that token can.
package vikunja

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrUnauthorized: the token is wrong, expired or lacks a permission.
var ErrUnauthorized = errors.New("vikunja refused the API token (wrong, expired, or missing a permission)")

type Client struct {
	base string // e.g. http://vikunja.vikunja.svc:3456
	http *http.Client
}

func New(baseURL string) *Client {
	return &Client{
		base: strings.TrimRight(baseURL, "/"),
		http: &http.Client{Timeout: 15 * time.Second},
	}
}

type Task struct {
	ID          int64     `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	ProjectID   int64     `json:"project_id"`
	Done        bool      `json:"done"`
	DueDate     time.Time `json:"due_date"` // zero (year 1) = none
	Priority    int       `json:"priority"`
	Updated     time.Time `json:"updated"`
}

type Project struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	IsArchived  bool   `json:"is_archived"`
}

func (c *Client) Projects(ctx context.Context, token string) ([]Project, error) {
	var out []Project
	err := c.do(ctx, token, http.MethodGet, "/api/v1/projects?per_page=500", nil, &out)
	return out, err
}

// CreateTaskFields adds a task with more than a title: due_date (RFC 3339),
// priority, description (HTML).
func (c *Client) CreateTaskFields(ctx context.Context, token string, projectID int64, fields map[string]any) (Task, error) {
	var t Task
	err := c.do(ctx, token, http.MethodPut, fmt.Sprintf("/api/v1/projects/%d/tasks", projectID), fields, &t)
	return t, err
}

// ErrNotFound: no such task (deleted, or not visible to this token).
var ErrNotFound = errors.New("vikunja: not found")

// GetTask reads a task. Raw is the task exactly as Vikunja sent it: an update
// sends the whole task back, because Vikunja resets fields an update leaves out.
func (c *Client) GetTask(ctx context.Context, token string, id int64) (Task, map[string]any, error) {
	var raw map[string]any
	if err := c.do(ctx, token, http.MethodGet, fmt.Sprintf("/api/v1/tasks/%d", id), nil, &raw); err != nil {
		return Task{}, nil, err
	}
	b, _ := json.Marshal(raw)
	var t Task
	if err := json.Unmarshal(b, &t); err != nil {
		return Task{}, nil, fmt.Errorf("vikunja task %d: %w", id, err)
	}
	return t, raw, nil
}

// UpdateTask saves a whole task (as read by GetTask, then changed).
func (c *Client) UpdateTask(ctx context.Context, token string, id int64, task map[string]any) (Task, error) {
	var t Task
	err := c.do(ctx, token, http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d", id), task, &t)
	return t, err
}

// DeleteTask removes a task.
func (c *Client) DeleteTask(ctx context.Context, token string, id int64) error {
	return c.do(ctx, token, http.MethodDelete, fmt.Sprintf("/api/v1/tasks/%d", id), nil, nil)
}

// Comment adds a comment (HTML) to a task.
func (c *Client) Comment(ctx context.Context, token string, taskID int64, html string) error {
	return c.do(ctx, token, http.MethodPut, fmt.Sprintf("/api/v1/tasks/%d/comments", taskID), map[string]any{"comment": html}, nil)
}

// OpenTasks lists a project's tasks that aren't done, oldest first.
func (c *Client) OpenTasks(ctx context.Context, token string, projectID int64) ([]Task, error) {
	var all []Task
	for page := 1; page <= 20; page++ {
		q := url.Values{"filter": {fmt.Sprintf("project = %d && done = false", projectID)},
			"sort_by": {"id"}, "order_by": {"asc"}, "per_page": {"50"}, "page": {strconv.Itoa(page)}}
		var ts []Task
		if err := c.do(ctx, token, http.MethodGet, "/api/v1/tasks?"+q.Encode(), nil, &ts); err != nil {
			return nil, err
		}
		for _, t := range ts {
			// Subprojects can be included by the filter: keep to this list.
			if t.ProjectID == projectID && !t.Done {
				all = append(all, t)
			}
		}
		if len(ts) < 50 {
			break
		}
	}
	return all, nil
}

type waitKey struct{}

// WaitOutLimits makes calls with this context wait when Vikunja says there
// were too many, rather than fail. For background work: it can take minutes.
func WaitOutLimits(ctx context.Context) context.Context {
	return context.WithValue(ctx, waitKey{}, true)
}

const maxWaits = 5 // per call

// limitWait is how long until Vikunja takes calls again, going by its reply.
func limitWait(h http.Header, now time.Time) time.Duration {
	d := 30 * time.Second
	if s, err := strconv.ParseInt(h.Get("X-Ratelimit-Reset"), 10, 64); err == nil {
		d = time.Unix(s+1, 0).Sub(now) // it's in whole seconds
	}
	return min(max(d, time.Second), 65*time.Second)
}

func (c *Client) do(ctx context.Context, token, method, path string, in, out any) error {
	var sent []byte
	if in != nil {
		var err error
		if sent, err = json.Marshal(in); err != nil {
			return err
		}
	}
	for waits := 0; ; waits++ {
		wait, err := c.once(ctx, token, method, path, sent, out)
		if wait == 0 || waits == maxWaits || ctx.Value(waitKey{}) == nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// once makes one call. After a 429 it also says how long to wait; Vikunja
// did nothing then, so the call can safely be made again.
func (c *Client) once(ctx context.Context, token, method, path string, sent []byte, out any) (time.Duration, error) {
	var body io.Reader
	if sent != nil {
		body = bytes.NewReader(sent)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if sent != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("vikunja %s %s: %w", method, pathOnly(path), err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return 0, ErrUnauthorized
	case resp.StatusCode == http.StatusNotFound:
		return 0, ErrNotFound
	case resp.StatusCode == http.StatusTooManyRequests:
		return limitWait(resp.Header, time.Now()), fmt.Errorf("vikunja %s %s: HTTP 429: too many requests", method, pathOnly(path))
	case resp.StatusCode >= 300:
		return 0, fmt.Errorf("vikunja %s %s: HTTP %d: %s", method, pathOnly(path), resp.StatusCode, snippet(raw))
	}
	if out == nil {
		return 0, nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return 0, fmt.Errorf("vikunja %s %s: unreadable reply: %w", method, pathOnly(path), err)
	}
	return 0, nil
}

func pathOnly(p string) string {
	p, _, _ = strings.Cut(p, "?")
	return p
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}
