package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/planner"
)

// withModel gives the site a model-hub whose model answers with these turns,
// one after the other.
func (s *site) withModel(turns ...string) {
	n := 0
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			io.WriteString(w, `{"id":1,"state":"queued"}`)
			return
		}
		if n == len(turns) {
			io.WriteString(w, `{"id":1,"state":"failed","error":"no such model"}`)
			return
		}
		n++
		json.NewEncoder(w).Encode(map[string]any{"id": 1, "state": "done", "result": map[string]any{"message": json.RawMessage(turns[n-1])}})
	}))
	s.t.Cleanup(hub.Close)
	s.h.Planner.HubURL, s.h.Planner.Model = hub.URL, "m"
	sealed, _ := s.h.Planner.Keys.Seal(planner.ConnectionContext("model-hub"), "x")
	if err := s.h.Store.SetConnection(context.Background(), "model-hub", sealed); err != nil {
		s.t.Fatal(err)
	}
}

func TestAFollowUpAndAnOldProposal(t *testing.T) {
	s := setup(t)
	const week = "/week/2026-12-20"
	s.plan[1] = mealie.Entry{ID: 1, Date: "2026-12-21", Type: "dinner", RecipeID: "a", RecipeScale: 1.5}
	b := s.signIn()
	propose := `{"content":"This?","tool_calls":[{"function":{"name":"change_meal","arguments":{"meal":"mon-dinner","recipe":3}}}]}`
	s.withModel(propose, `{"content":""}`, `{"content":"Which night?"}`, propose, `{"content":""}`)
	for _, text := range []string{"not that on Monday", "something else", "Monday"} {
		b.do("POST", week+"/change", url.Values{"text": {text}})
		s.h.Wait()
	}
	o := s.h.offers["2026-12-20"]
	if o == nil || len(o.before) != 2 || o.before[0].Ask != "not that on Monday" || !strings.Contains(o.before[0].Said, "Monday dinner: Dish <c>") || o.before[1].Said != "Which night?" {
		t.Fatalf("%+v", o)
	}
	accept := func() string {
		_, _, h := b.do("POST", week+"/change/answer", url.Values{"offer": {o.ID}, "answer": {"yes"}})
		return h.Get("Location")
	}
	now := s.h.Now
	s.h.Now = func() time.Time { return now().AddDate(0, 0, 4) } // the Tuesday after
	if l := accept(); !strings.Contains(l, "c=gone") {
		t.Error("a meal that's past:", l)
	}
	s.h.Now = now
	o.made = o.made.Add(-offerLife - time.Minute)
	s.h.offers["2026-12-20"] = o
	if l := accept(); !strings.Contains(l, "c=old") || s.plan[1].RecipeID != "a" {
		t.Error("an old proposal:", l)
	}
}

func TestAskingForAChange(t *testing.T) {
	s := setup(t)
	const week = "/week/2026-12-20"
	s.plan[1] = mealie.Entry{ID: 1, Date: "2026-12-21", Type: "dinner", RecipeID: "a", RecipeScale: 1.5}
	b := s.signIn()
	if _, body, _ := b.do("GET", week, nil); strings.Contains(body, "Change this week") {
		t.Error("offered without a model")
	}
	s.withModel(`{"content":"","tool_calls":[{"function":{"name":"change_meal","arguments":{"meal":"mon-dinner","recipe":3}}}]}`,
		`{"content":"How about <b>this</b>?"}`, `{"content":"Which night?"}`)
	if code, _, _ := b.do("POST", week+"/change", url.Values{"text": {"x"}, "csrf": {"wrong"}}); code != http.StatusForbidden {
		t.Error("a wrong CSRF token:", code)
	}
	if _, _, h := b.do("POST", week+"/change", url.Values{"text": {strings.Repeat("x", 201)}}); !strings.Contains(h.Get("Location"), "c=length") {
		t.Error(h.Get("Location"))
	}
	if _, _, h := b.do("POST", "/week/2026-12-06/change", url.Values{"text": {"tacos"}}); !strings.Contains(h.Get("Location"), "c=past") {
		t.Error(h.Get("Location"))
	}
	if code, _, _ := b.do("POST", week+"/change", url.Values{"text": {"not that on Monday"}}); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	s.h.Wait()
	_, body, _ := b.do("GET", week, nil)
	if !strings.Contains(body, "Monday dinner: Dish &lt;c&gt;") || !strings.Contains(body, "instead of Dish &lt;a&gt;") || !strings.Contains(body, "How about &lt;b&gt;this") {
		t.Fatal(body)
	}
	if s.plan[1].RecipeID != "a" {
		t.Fatal("changed before it was accepted")
	}
	id := regexp.MustCompile(`name="offer" value="([^"]+)"`).FindStringSubmatch(body)[1]
	if _, _, h := b.do("POST", week+"/change/answer", url.Values{"offer": {"other"}, "answer": {"yes"}}); !strings.Contains(h.Get("Location"), "c=old") || s.plan[1].RecipeID != "a" {
		t.Error("another proposal was accepted")
	}
	if _, _, h := b.do("POST", week+"/change/answer", url.Values{"offer": {id}, "answer": {"yes"}}); !strings.HasSuffix(h.Get("Location"), "?m=swapped") || s.plan[1].RecipeID != "c" {
		t.Error(h.Get("Location"), s.plan[1])
	}
	if _, _, h := b.do("POST", week+"/change/answer", url.Values{"offer": {id}, "answer": {"yes"}}); !strings.Contains(h.Get("Location"), "c=old") {
		t.Error("accepted twice:", h.Get("Location"))
	}

	// A question changes nothing, and the page says so.
	b.do("POST", week+"/change", url.Values{"text": {"swap one"}})
	s.h.Wait()
	if _, body, _ = b.do("GET", week, nil); !strings.Contains(body, "Nothing to change yet.") || !strings.Contains(body, "Which night?") || strings.Contains(body, "Make this change") {
		t.Error("the question isn't shown as one")
	}
	// The model fails.
	b.do("POST", week+"/change", url.Values{"text": {"Monday"}})
	s.h.Wait()
	if _, body, _ = b.do("GET", week, nil); !strings.Contains(body, "couldn&#39;t be worked out") && !strings.Contains(body, "couldn't be worked out") {
		t.Error("a failure isn't mentioned")
	}
}
