package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPasswords(t *testing.T) {
	ctx := context.Background()
	h, err := HashPassword(ctx, pw)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := HashPassword(ctx, pw); again == h {
		t.Error("two hashes of a password are the same")
	}
	for try, want := range map[string]bool{pw: true, pw + ".": false, "": false, strings.Repeat("x", MaxPasswordLen+1): false} {
		if ok, err := VerifyPassword(ctx, h, try); ok != want || err != nil {
			t.Errorf("%.40q: %v %v", try, ok, err)
		}
	}
	for _, bad := range []string{"", "plain", "$argon2id$v=19$m=65536,t=3,p=2$c2FsdHNhbHQ$", "$argon2id$v=19$m=999999999,t=3,p=2$c2FsdHNhbHQ$AAAA"} {
		if ok, err := VerifyPassword(ctx, bad, pw); ok || !errors.Is(err, ErrBadHash) {
			t.Errorf("%q: %v %v", bad, ok, err)
		}
	}
}

// A wrong username must take what a wrong password takes: the one that is
// written out is a real hash with the parameters new passwords get.
func TestTheDummyHashHasTodaysParameters(t *testing.T) {
	ctx := context.Background()
	if ok, err := VerifyPassword(ctx, dummyHash, dummyPassword); !ok || err != nil {
		t.Fatal("not a hash of dummyPassword", err)
	}
	h, _ := HashPassword(ctx, dummyPassword)
	params := func(h string) string { return strings.Join(strings.Split(h, "$")[:4], "$") }
	if params(h) != params(dummyHash) || len(h) != len(dummyHash) {
		t.Fatalf("the parameters changed: make dummyHash again\n%s\n%s", h, dummyHash)
	}
}

func TestSignInsAtOnceTakeTurns(t *testing.T) {
	ctx := context.Background()
	h, err := HashPassword(ctx, pw)
	if err != nil {
		t.Fatal(err)
	}
	var peak atomic.Uint64
	done := make(chan struct{})
	go func() {
		for {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			peak.Store(max(peak.Load(), m.HeapInuse))
			select {
			case <-done:
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
	}()
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, err := VerifyPassword(ctx, h, pw); err != nil && !errors.Is(err, ErrBusy) || err == nil && !ok {
				t.Error("the wrong answer", ok, err)
			}
		}()
	}
	wg.Wait()
	close(done)
	if mb := peak.Load() >> 20; mb > 120 {
		t.Fatalf("peak heap %d MB", mb)
	}
}

func TestTheWaitForATurnEnds(t *testing.T) {
	hashing <- struct{}{} // someone else's turn
	defer func(d time.Duration) { hashWait = d; <-hashing }(hashWait)
	hashWait = 10 * time.Millisecond
	if ok, err := VerifyPassword(context.Background(), dummyHash, "x"); ok || !errors.Is(err, ErrBusy) {
		t.Fatal("no end to the wait", ok, err)
	}
	hashWait = time.Hour
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := HashPassword(gone, pw); !errors.Is(err, ErrBusy) {
		t.Fatal("kept waiting for someone who left", err)
	}
}

func TestABusySignInSaysTryAgain(t *testing.T) {
	s := setup(t)
	hashing <- struct{}{}
	defer func(d time.Duration) { hashWait = d; <-hashing }(hashWait)
	hashWait = 10 * time.Millisecond
	r := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(url.Values{"username": {"Ann"}, "password": {pw}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.h.login(w, r)
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), "Try again") || len(w.Result().Cookies()) > 0 {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
}

func BenchmarkVerifyPassword(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		_, _ = VerifyPassword(context.Background(), dummyHash, "wrong")
	}
}
