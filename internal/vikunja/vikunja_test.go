package vikunja

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLimitWait(t *testing.T) {
	now := time.Unix(1000, 0)
	for reset, want := range map[string]time.Duration{
		"1020": 21 * time.Second, "900": time.Second, "999999": 65 * time.Second, "": 30 * time.Second, "soon": 30 * time.Second,
	} {
		h := http.Header{}
		h.Set("X-Ratelimit-Reset", reset)
		if got := limitWait(h, now); got != want {
			t.Errorf("reset %q: %v, want %v", reset, got, want)
		}
	}
}

func TestWaitOutLimits(t *testing.T) {
	calls, refuse := 0, 1
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls++; calls <= refuse {
			w.Header().Set("X-Ratelimit-Reset", fmt.Sprint(time.Now().Unix()))
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		fmt.Fprint(w, "[]")
	}))
	defer s.Close()
	c := New(s.URL)
	if _, err := c.Projects(context.Background(), "x"); err == nil || calls != 1 {
		t.Fatalf("a page would wait: %v after %d calls", err, calls)
	}
	calls = 0
	if _, err := c.Projects(WaitOutLimits(context.Background()), "x"); err != nil || calls != 2 {
		t.Fatalf("%v after %d calls", err, calls)
	}
	calls, refuse = 0, 100
	ctx, cancel := context.WithTimeout(WaitOutLimits(context.Background()), 100*time.Millisecond)
	defer cancel()
	if _, err := c.Projects(ctx, "x"); err == nil || calls != 1 {
		t.Fatalf("didn't stop: %v after %d calls", err, calls)
	}
}
