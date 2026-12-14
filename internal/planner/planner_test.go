package planner

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"meal-planner/internal/crypto"
	"meal-planner/internal/notify"
	"meal-planner/internal/schedule"
	"meal-planner/internal/store"
	"meal-planner/internal/vikunja"
)

type sent struct{ topic, title, body, click string }

type fixture struct {
	p     *Planner
	mu    sync.Mutex
	sent  []sent
	fail  map[string]bool // topics ntfy refuses
	vkOut bool            // Vikunja is down
}

func setup(t *testing.T) *fixture {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := store.ResetForTests(ctx, st); err != nil {
		t.Fatal(err)
	}
	keys, _ := crypto.Parse("1:" + crypto.NewKey())
	f := &fixture{fail: map[string]bool{}}
	nt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		topic := strings.TrimPrefix(r.URL.Path, "/")
		if f.fail[topic] {
			http.Error(w, "no", http.StatusTooManyRequests)
			return
		}
		b, _ := io.ReadAll(r.Body)
		f.sent = append(f.sent, sent{topic, r.Header.Get("Title"), string(b), r.Header.Get("Click")})
	}))
	t.Cleanup(nt.Close)
	vk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.vkOut || r.Header.Get("Authorization") != "Bearer vk" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/projects") {
			json.NewEncoder(w).Encode([]vikunja.Project{{ID: 7, Title: "Meal requests"}, {ID: 8, Title: "Groceries"}})
			return
		}
		json.NewEncoder(w).Encode([]vikunja.Task{{ID: 1, Title: "secret tacos", ProjectID: 7}, {ID: 2, Title: "soup", ProjectID: 7}})
	}))
	t.Cleanup(vk.Close)
	sealed, _ := keys.Seal(ConnectionContext("vikunja"), "vk")
	if err := st.SetConnection(ctx, "vikunja", sealed); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a", "b"} {
		id, err := st.AddPerson(ctx, n)
		if err != nil {
			t.Fatal(err)
		}
		topic, _ := keys.Seal(TopicContext(id), "topic-"+n)
		if err := st.SetNtfyTopic(ctx, id, topic); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.AddPerson(ctx, "no-topic"); err != nil {
		t.Fatal(err)
	}
	f.p = &Planner{Store: st, Keys: keys, Vikunja: vikunja.New(vk.URL), Ntfy: notify.New(nt.URL),
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		PromptAt: schedule.Slot{Day: time.Thursday, Hour: 17}, RequestsProject: "meal requests", VikunjaLink: "https://v/"}
	return f
}

func thursday(h, m int) time.Time { return time.Date(2026, 12, 17, h, m, 0, 0, time.UTC) }

func TestPromptOncePerWeek(t *testing.T) {
	f, ctx := setup(t), context.Background()
	for _, at := range []time.Time{thursday(16, 59), thursday(17, 0), thursday(17, 1), thursday(21, 0)} {
		if err := f.p.Tick(ctx, at); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.sent) != 2 {
		t.Fatalf("sent %v", f.sent)
	}
	m := f.sent[0]
	if m.body != "Add them to the list this evening. 2 there so far." || m.click != "https://v/projects/7" {
		t.Fatalf("%+v", m)
	}
	if strings.Contains(m.title+m.body, "tacos") {
		t.Fatal("a request's text was sent")
	}
	if err := f.p.Tick(ctx, thursday(17, 0).AddDate(0, 0, 7)); err != nil || len(f.sent) != 4 {
		t.Fatalf("next week: %v, %d sent", err, len(f.sent))
	}
}

func TestOneFailureIsRetriedAlone(t *testing.T) {
	f, ctx := setup(t), context.Background()
	f.fail["topic-a"] = true
	if err := f.p.Tick(ctx, thursday(17, 0)); err == nil || strings.Contains(err.Error(), "topic-a") {
		t.Fatalf("err %v", err)
	}
	f.fail["topic-a"] = false
	if err := f.p.Tick(ctx, thursday(17, 1)); err != nil {
		t.Fatal(err)
	}
	if len(f.sent) != 2 || f.sent[0].topic != "topic-b" || f.sent[1].topic != "topic-a" {
		t.Fatalf("sent %v", f.sent)
	}
}

func TestAsksWithoutVikunja(t *testing.T) {
	f := setup(t)
	f.vkOut = true
	if err := f.p.Tick(context.Background(), thursday(17, 0)); err != nil {
		t.Fatal(err)
	}
	if len(f.sent) != 2 || f.sent[0].body != "Add them to the list this evening." || f.sent[0].click != "https://v/" {
		t.Fatalf("sent %v", f.sent)
	}
}

func TestFindProject(t *testing.T) {
	ps := []vikunja.Project{{ID: 1, Title: "Groceries", IsArchived: true}, {ID: 2, Title: " groceries"}, {ID: 3, Title: "X"}, {ID: 4, Title: "x"}}
	if p, err := FindProject(ps, "Groceries"); err != nil || p.ID != 2 {
		t.Fatalf("%v %v", p, err)
	}
	for _, bad := range []string{"none", "X"} {
		if _, err := FindProject(ps, bad); err == nil {
			t.Errorf("%q found", bad)
		}
	}
}
