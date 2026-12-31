package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
)

// Every page with a recipe on it says when that has something that is kept out.
func TestThePagesWarn(t *testing.T) {
	const byName, labels = "This has it, by name: cod.", "read every label for fish"
	for name, c := range map[string]struct {
		st       plan.Settings
		has, not []string
	}{
		"allergy":   {plan.Settings{Allergies: "fish"}, []string{byName}, []string{"you don&#39;t use"}},
		"don't use": {plan.Settings{KeepOut: "fish"}, []string{"You don&#39;t use fish, and this has it: cod."}, []string{"llergy", "read every label"}},
		"rather":    {plan.Settings{PreferNot: "fish"}, []string{"has fish", "rather avoid fish"}, []string{"llergy", "You don&#39;t use"}},
		"nothing":   {plan.Settings{}, nil, []string{"has fish", "llergy", "You don&#39;t use", "rather avoid"}},
	} {
		s := setup(t)
		s.plan[1] = mealie.Entry{ID: 1, Date: "2026-12-21", Type: "dinner", RecipeID: "a", RecipeScale: 1}
		s.h.Planner.Defaults.Allergies, s.h.Planner.Defaults.KeepOut, s.h.Planner.Defaults.PreferNot = c.st.Allergies, c.st.KeepOut, c.st.PreferNot
		b := s.signIn()
		for _, path := range []string{"/week/2026-12-20", "/week/2026-12-20/mon-dinner", "/recipes", "/recipe/a", "/cook/2026-12-21/dinner"} {
			code, body, _ := b.do("GET", path, nil)
			if code != http.StatusOK {
				t.Fatal(name, path, code)
			}
			found := len(c.has) == 0
			for _, x := range append(c.has, "is on your allergy list", "you don&#39;t use fish") {
				found = found || strings.Contains(body, x)
			}
			if !found && !(path == "/recipes" && name == "rather") {
				t.Errorf("%s: nothing on %s", name, path)
			}
			for _, x := range c.not {
				if strings.Contains(body, x) && !(name == "allergy" && x == "you don&#39;t use") {
					t.Errorf("%s: %q on %s", name, x, path)
				}
			}
			if cooks := strings.HasPrefix(path, "/cook") || path == "/recipe/a"; name == "allergy" && cooks != strings.Contains(body, labels) {
				t.Errorf("labels on %s: %v", path, !cooks)
			}
		}
	}
}

func TestAskingAboutAnAllergyOverHTTP(t *testing.T) {
	s := setup(t)
	s.withModel(`{"content":"{\"answer\":\"Yes, it's safe. Serve it hot.\",\"changes\":[],\"steps\":[]}"}`)
	b := s.signIn()
	b.do("GET", "/cook/recipe/a", nil)
	for _, q := range []string{"My son can’t have fish, is this ok?", "Is there fish in this?"} { // the second time the model is down
		b.do("POST", "/cook/recipe/a", url.Values{"do": {"ask"}, "text": {q}, "step": {"0"}})
		s.h.Wait()
	}
	_, body, _ := b.do("GET", "/cook/recipe/a", nil)
	if strings.Count(body, "Cod usually has fish. Other things can have it too, so read the labels.") != 2 || !strings.Contains(body, "read the labels. Serve it hot.") || strings.Contains(body, "it&#39;s safe") {
		t.Error(body)
	}
	if st, err := s.h.Planner.Settings(context.Background()); err != nil || st.Allergies != "" {
		t.Error("what is said while cooking stays there:", st.Allergies, err)
	}
}
