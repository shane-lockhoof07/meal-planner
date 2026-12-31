package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"meal-planner/internal/crypto"
	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
	"meal-planner/internal/planner"
	"meal-planner/internal/store"
	"meal-planner/internal/vikunja"
)

const pw = "a long enough password"

type site struct {
	t    *testing.T
	h    *Handler
	srv  *httptest.Server
	mu   sync.Mutex
	plan map[int64]mealie.Entry
	asks []string
}

// other is Mealie and Vikunja, just enough of them.
func (s *site) other(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply := func(v any) { json.NewEncoder(w).Encode(v) }
	name := func(id string) mealie.Recipe {
		one := 1.0
		return mealie.Recipe{ID: id, Slug: id, Name: "Dish <" + id + ">", UpdatedAt: "1", Image: "1", Servings: 4, Ingredients: []mealie.Ingredient{{Quantity: &one, Food: &mealie.Food{ID: "c", Name: "cod"}}}}
	}
	ids := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"}
	switch p := r.URL.Path; {
	case p == "/api/households/mealplans" && r.Method == http.MethodGet:
		items := []mealie.Entry{}
		for _, e := range s.plan {
			if e.Date >= r.URL.Query().Get("start_date") && e.Date <= r.URL.Query().Get("end_date") {
				items = append(items, e)
			}
		}
		reply(map[string]any{"items": items, "total_pages": 1})
	case strings.HasPrefix(p, "/api/households/mealplans"):
		var e mealie.Entry
		json.NewDecoder(r.Body).Decode(&e)
		if e.ID == 0 {
			e.ID = int64(len(s.plan) + 1)
		}
		s.plan[e.ID] = e
		reply(e)
	case p == "/api/recipes":
		var items []mealie.Recipe
		for _, id := range ids {
			items = append(items, name(id))
		}
		reply(map[string]any{"items": items, "total_pages": 1})
	case strings.HasPrefix(p, "/api/media/"):
		w.Header().Set("Content-Type", "image/webp")
		io.WriteString(w, "a picture")
	case p == "/api/recipes/gone":
		w.WriteHeader(http.StatusNotFound)
	case strings.HasPrefix(p, "/api/recipes/"):
		reply(name(strings.TrimPrefix(p, "/api/recipes/")))
	case strings.HasSuffix(p, "/projects"):
		reply([]vikunja.Project{{ID: 7, Title: "Meal requests"}, {ID: 8, Title: "Groceries"}})
	case r.Method == http.MethodPut:
		var t map[string]any
		json.NewDecoder(r.Body).Decode(&t)
		s.asks = append(s.asks, t["title"].(string))
		t["id"] = 1
		reply(t)
	default:
		reply([]any{})
	}
}

func setup(t *testing.T) *site {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := store.ResetForTests(ctx, st); err != nil {
		t.Fatal(err)
	}
	s := &site{t: t, plan: map[int64]mealie.Entry{}}
	other := httptest.NewServer(http.HandlerFunc(s.other))
	t.Cleanup(other.Close)
	keys, _ := crypto.Parse("1:" + crypto.NewKey())
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	p := &planner.Planner{Store: st, Keys: keys, Log: log, Mealie: mealie.New(other.URL), Vikunja: vikunja.New(other.URL),
		RequestsProject: "Meal requests", GroceriesProject: "Groceries", Defaults: plan.Defaults()}
	for _, c := range []string{"mealie", "vikunja"} {
		sealed, _ := keys.Seal(planner.ConnectionContext(c), "x")
		if err := st.SetConnection(ctx, c, sealed); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"Ann", "Ben"} {
		id, err := st.AddPerson(ctx, n)
		if err != nil {
			t.Fatal(err)
		}
		if n == "Ann" {
			hash, err := HashPassword(ctx, pw)
			if err != nil {
				t.Fatal(err)
			}
			if err := st.SetPassword(ctx, id, hash); err != nil {
				t.Fatal(err)
			}
		}
	}
	s.h = New(st, p, log)
	s.h.MealieLink = "https://mealie"
	s.h.Now = func() time.Time { return time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC) } // a Friday
	mux := http.NewServeMux()
	s.h.Register(mux)
	s.srv = httptest.NewServer(mux)
	t.Cleanup(s.srv.Close)
	return s
}

type browser struct {
	s      *site
	cookie string
	csrf   string
}

func (b *browser) do(method, path string, form url.Values, hdr ...string) (int, string, http.Header) {
	b.s.t.Helper()
	var body io.Reader
	if form != nil {
		if b.csrf != "" && form.Get("csrf") == "" {
			form.Set("csrf", b.csrf)
		}
		body = strings.NewReader(form.Encode())
	}
	r, _ := http.NewRequest(method, b.s.srv.URL+path, body)
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if b.cookie != "" {
		r.Header.Set("Cookie", CookieName+"="+b.cookie)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		b.s.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	for _, c := range resp.Cookies() {
		if c.Name == CookieName {
			if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
				b.s.t.Error("a weak cookie")
			}
			b.cookie = c.Value
		}
	}
	if m := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindSubmatch(raw); m != nil {
		b.csrf = string(m[1])
	}
	return resp.StatusCode, string(raw), resp.Header
}

func (s *site) signIn() *browser {
	b := &browser{s: s}
	if code, _, _ := b.do("POST", "/login", url.Values{"username": {"ann"}, "password": {pw}}); code != http.StatusSeeOther || b.cookie == "" {
		s.t.Fatal("sign-in:", code)
	}
	b.do("GET", "/settings", nil)
	return b
}

func TestSignIn(t *testing.T) {
	s := setup(t)
	b := &browser{s: s}
	for _, path := range []string{"/", "/week/2026-12-20", "/week/2026-12-20/mon-dinner", "/settings"} {
		if code, _, h := b.do("GET", path, nil); code != http.StatusSeeOther || h.Get("Location") != "/login" {
			t.Errorf("%s: %d", path, code)
		}
	}
	for _, path := range []string{"/week/2026-12-20/draft", "/week/2026-12-20/groceries", "/week/2026-12-20/mon-dinner", "/requests", "/settings", "/settings/password"} {
		if code, _, _ := b.do("POST", path, url.Values{}); code != http.StatusUnauthorized {
			t.Errorf("%s: %d", path, code)
		}
	}
	// Wrong password, unknown name, and a person without a password look the same.
	var said []string
	for _, n := range []string{"Ann", "Zoe", "Ben"} {
		code, body, _ := b.do("POST", "/login", url.Values{"username": {n}, "password": {"not the password"}})
		if code != http.StatusUnauthorized {
			t.Errorf("%s: %d", n, code)
		}
		said = append(said, strings.ReplaceAll(body, n, ""))
	}
	if said[0] != said[1] || said[1] != said[2] {
		t.Error("the answers differ")
	}
	if code, _, _ := b.do("POST", "/login", url.Values{"username": {"Ann"}, "password": {pw}}, "Origin", "https://evil.example"); code != http.StatusForbidden {
		t.Error("another site signed in:", code)
	}
	for i := 0; i < 5; i++ {
		b.do("POST", "/login", url.Values{"username": {"Ann"}, "password": {"guess guess guess"}})
	}
	if code, _, _ := b.do("POST", "/login", url.Values{"username": {"Ann"}, "password": {pw}}); code != http.StatusTooManyRequests {
		t.Error("guessing isn't limited:", code)
	}
}

func TestForms(t *testing.T) {
	s := setup(t)
	b := s.signIn()
	if code, _, _ := b.do("POST", "/settings", url.Values{"csrf": {"wrong"}}); code != http.StatusForbidden {
		t.Error("a wrong CSRF token:", code)
	}
	if code, _, _ := b.do("POST", "/requests", url.Values{"text": {"x"}}, "Origin", "https://evil.example"); code != http.StatusForbidden {
		t.Error("another site's form:", code)
	}
	for _, path := range []string{"/week/2026-12-21", "/week/nonsense", "/week/2030-01-06", "/week/2026-12-20/mon-lunch"} {
		if code, _, _ := b.do("GET", path, nil); code != http.StatusNotFound {
			t.Errorf("%s: %d", path, code)
		}
	}
	if code, _, h := b.do("POST", "/requests", url.Values{"text": {"  tacos   Friday "}, "week": {"2026-12-20"}}); code != http.StatusSeeOther || h.Get("Location") != "/week/2026-12-20?m=asked" || s.asks[0] != "tacos Friday" {
		t.Error(code, s.asks)
	}
	b.do("POST", "/logout", url.Values{})
	b.cookie = strings.Repeat("a", 43)
	if code, _, _ := b.do("GET", "/settings", nil); code != http.StatusSeeOther {
		t.Error("signed in with a made-up cookie")
	}
}

func TestWeek(t *testing.T) {
	s := setup(t)
	b := s.signIn()
	if _, _, h := b.do("GET", "/", nil); h.Get("Location") != "/week/2026-12-20" {
		t.Error("on a Friday, home is", h.Get("Location"))
	}
	if code, _, _ := b.do("POST", "/week/2026-12-13/draft", url.Values{}); code != http.StatusBadRequest {
		t.Error("drafted a week that has begun:", code)
	}
	if code, _, _ := b.do("POST", "/week/2026-12-20/draft", url.Values{}); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	s.h.Wait()
	code, body, h := b.do("GET", "/week/2026-12-20", nil)
	if code != http.StatusOK || strings.Count(body, `class="meal recipe"`) != 9 || strings.Count(body, "Leftovers") != 5 {
		t.Fatal(code, body)
	}
	if strings.Contains(body, "<a>") || !strings.Contains(body, "Dish &lt;a&gt;") || !strings.Contains(body, `href="/recipe/a"`) {
		t.Error("names or links")
	}
	if strings.Contains(body, "<script") || !strings.Contains(h.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Error("scripts")
	}
	if code, body, _ := b.do("GET", "/week/2026-12-20/mon-dinner", nil); code != http.StatusOK || strings.Count(body, ">Use</button>") != 10 {
		t.Error(code, strings.Count(body, ">Use</button>"))
	}
	if code, _, h := b.do("POST", "/week/2026-12-20/mon-dinner", url.Values{"title": {"Eating out"}}); code != http.StatusSeeOther || !strings.HasSuffix(h.Get("Location"), "?m=swapped") {
		t.Error(code, h)
	}
	if _, body, _ := b.do("GET", "/week/2026-12-20", nil); !strings.Contains(body, "Eating out") {
		t.Error("the change isn't there")
	}
	if _, _, h := b.do("POST", "/week/2026-12-20/mon-dinner", url.Values{"recipe": {"nope"}}); !strings.HasSuffix(h.Get("Location"), "?e=swap") {
		t.Error(h)
	}
}

// withRev opens the settings and puts their revision in a form, as the page does.
func (b *browser) withRev(form url.Values) string {
	b.s.t.Helper()
	_, body, _ := b.do("GET", "/settings", nil)
	m := regexp.MustCompile(`name="rev" value="([^"]+)"`).FindStringSubmatch(body)
	if m == nil {
		b.s.t.Fatal("no revision in the form")
	}
	form.Set("rev", m[1])
	return body
}

func TestSettingsAreNotSavedOverNewerOnes(t *testing.T) {
	s, ctx := setup(t), context.Background()
	b := s.signIn()
	form := func(kv ...string) url.Values {
		f := url.Values{"servings": {"3"}, "weeknight_min": {"45"}, "reheat_min": {"30"}, "max_suggestions": {"0"}, "fewer_items": {"2"}, "lunch_at": {"12:00"}, "dinner_at": {"18:00"}, "shop_by": {"12:00"}}
		for i := 0; i < len(kv); i += 2 {
			f.Set(kv[i], kv[i+1])
		}
		return f
	}
	saved := func() plan.Settings {
		st, err := s.h.Planner.Settings(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	first, second := form("allergies", "peanut", "keep_out", "tofu", "prefer_not", "gluten"), form("note", "from a page that was open before")
	b.withRev(first)
	b.withRev(second)
	if code, _, _ := b.do("POST", "/settings", first); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	code, body, _ := b.do("POST", "/settings", second)
	if code != http.StatusConflict || !strings.Contains(body, "Not saved") || !strings.Contains(body, `name="allergies" value="peanut"`) {
		t.Error(code, body)
	}
	// A page from before there was a revision, or one that lost it.
	if code, _, _ := b.do("POST", "/settings", form()); code != http.StatusConflict {
		t.Error(code)
	}
	if st := saved(); st.Allergies != "peanut" || st.KeepOut != "tofu" || st.PreferNot != "gluten" || st.Note != "" {
		t.Errorf("%+v", st)
	}
	// What an older version of the planner saves counts as a change too.
	b.withRev(second)
	if err := s.h.Store.SaveSettings(ctx, map[string]any{"servings": 2, "keep_out": "mushroom, peanut"}); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := b.do("POST", "/settings", second); code != http.StatusConflict || saved().KeepOut != "mushroom, peanut" {
		t.Error(code, saved())
	}
	body = b.withRev(form())
	for _, want := range []string{`name="keep_out" value="mushroom, peanut"`, "<b>peanut</b> (don&#39;t use): peanuts, and what is made with them", "<b>mushroom</b> (don&#39;t use): any mushroom"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %s in %s", want, body)
		}
	}
	// What is wrong stays in the form, with the revision it was made from.
	bad := form("allergies", "milk", "servings", "99")
	b.withRev(bad)
	if code, body, _ := b.do("POST", "/settings", bad); code != http.StatusBadRequest || !strings.Contains(body, `value="milk"`) || !strings.Contains(body, bad.Get("rev")) {
		t.Error(code)
	}
}

func TestNoFormForSettingsThatCannotBeRead(t *testing.T) {
	s, ctx := setup(t), context.Background()
	b := s.signIn()
	b.withRev(url.Values{})
	if err := s.h.Store.SaveSettings(ctx, map[string]any{"allergies": "peanut", "servings": "not a number"}); err != nil {
		t.Fatal(err)
	}
	check := func(what string, want, code int, body string) {
		t.Helper()
		if code != want || strings.Contains(body, `action="/settings"`) || strings.Contains(body, `name="servings"`) || !strings.Contains(body, "The settings can&#39;t be read right now") {
			t.Errorf("%s: %d %s", what, code, body)
		}
	}
	code, body, _ := b.do("GET", "/settings", nil)
	check("the page", http.StatusServiceUnavailable, code, body)
	code, body, _ = b.do("POST", "/settings/password", url.Values{"current": {"wrong wrong wrong"}, "new": {"another long one"}, "again": {"another long one"}})
	check("a wrong password", http.StatusForbidden, code, body)
	if !strings.Contains(body, "The current password is wrong.") {
		t.Error(body)
	}
	code, body, _ = b.do("POST", "/settings", url.Values{"servings": {"3"}, "weeknight_min": {"45"}, "reheat_min": {"30"}, "max_suggestions": {"0"}, "fewer_items": {"2"}, "lunch_at": {"12:00"}, "dinner_at": {"18:00"}, "shop_by": {"12:00"}, "rev": {"none"}})
	check("saving", http.StatusServiceUnavailable, code, body)
}

func TestSettingsAndPassword(t *testing.T) {
	s := setup(t)
	b, other := s.signIn(), s.signIn()
	form := url.Values{"servings": {"4"}, "weeknight_min": {"45"}, "reheat_min": {"30"}, "max_suggestions": {"1"}, "fewer_items": {"3"}, "never_buy": {"salt, sumac"}, "lunch_at": {"11:30"}, "dinner_at": {"18:00"}, "shop_by": {"12:00"},
		"targets": {"fish>=2 dinners"}, "feeds": {"https://a.example/feed/\r\nhttps://b.example/feed/"}}
	b.withRev(form)
	if code, _, _ := b.do("POST", "/settings", form); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	st, err := s.h.Planner.Settings(context.Background())
	if err != nil || st.Servings != 4 || len(st.FeedList()) != 2 || st.Targets != "fish>=2 dinners" || st.FewerItems != 3 || st.NeverBuy != "salt, sumac" || st.LunchAt != "11:30" {
		t.Fatalf("%+v %v", st, err)
	}
	form.Set("targets", "unicorns>=2")
	if code, body, _ := b.do("POST", "/settings", form); code != http.StatusBadRequest || !strings.Contains(body, "unicorns&gt;=2") {
		t.Error(code)
	}
	if code, _, _ := b.do("POST", "/settings/password", url.Values{"current": {"wrong wrong wrong"}, "new": {"another long one"}, "again": {"another long one"}}); code != http.StatusForbidden {
		t.Error(code)
	}
	if code, _, _ := b.do("POST", "/settings/password", url.Values{"current": {pw}, "new": {"another long one"}, "again": {"another long one"}}); code != http.StatusSeeOther {
		t.Error(code)
	}
	if code, _, _ := b.do("GET", "/settings", nil); code != http.StatusOK {
		t.Error("the one who changed it is signed out")
	}
	if code, _, _ := other.do("GET", "/settings", nil); code != http.StatusSeeOther {
		t.Error("the other browser is still signed in")
	}
}

func TestSummary(t *testing.T) {
	s := setup(t)
	s.plan[1] = mealie.Entry{ID: 1, Date: "2026-12-18", Type: "dinner", RecipeID: "a", RecipeScale: 1}
	s.plan[2] = mealie.Entry{ID: 2, Date: "2026-12-19", Type: "dinner", Title: "Eating out"}
	token := NewToken()
	if err := s.h.Store.SetReader(context.Background(), "ha", HashToken(token)); err != nil {
		t.Fatal(err)
	}
	b := &browser{s: s}
	for _, a := range []string{"", "Bearer ", "Bearer " + NewToken(), token} {
		if code, _, _ := b.do("GET", "/api/today", nil, "Authorization", a); code != http.StatusUnauthorized {
			t.Errorf("%q: %d", a, code)
		}
	}
	code, body, _ := b.do("GET", "/api/today", nil, "Authorization", "Bearer "+token)
	var got planner.Today
	if err := json.Unmarshal([]byte(body), &got); err != nil || code != http.StatusOK {
		t.Fatal(code, body)
	}
	if got.Dinner != "Dish <a>" || got.Tomorrow != "Eating out" || got.NextReady || len(got.Week) != 7 {
		t.Errorf("%+v", got)
	}
	// It reads, nothing more.
	if code, _, _ := b.do("POST", "/requests", url.Values{"text": {"x"}}, "Authorization", "Bearer "+token); code != http.StatusUnauthorized {
		t.Error("the token can write:", code)
	}
}

func TestTheMealsFeed(t *testing.T) {
	s := setup(t)
	s.plan[1] = mealie.Entry{ID: 1, Date: "2026-12-17", Type: "dinner", RecipeID: "a", RecipeScale: 2}
	s.plan[2] = mealie.Entry{ID: 2, Date: "2026-12-18", Type: "lunch", Title: "Leftovers", Text: "From Thursday's dinner."}
	s.plan[3] = mealie.Entry{ID: 3, Date: "2026-12-18", Type: "dinner", Title: "Eating out"}
	s.plan[4] = mealie.Entry{ID: 4, Date: "2026-12-18", Type: "side", Title: "Cook ahead"}
	token := NewToken()
	if err := s.h.Store.SetReader(context.Background(), "diary", HashToken(token)); err != nil {
		t.Fatal(err)
	}
	b := &browser{s: s}
	const day = "/api/meals?from=2026-12-18&to=2026-12-18"
	if code, _, _ := b.do("GET", day, nil); code != http.StatusUnauthorized {
		t.Error("open without a token:", code)
	}
	get := func(path string) (int, []planner.FeedMeal) {
		code, body, _ := b.do("GET", path, nil, "Authorization", "Bearer "+token)
		var got struct{ Meals []planner.FeedMeal }
		_ = json.Unmarshal([]byte(body), &got)
		return code, got.Meals
	}
	// Leftovers are the dinner they came from, even when that was the day
	// before the first one asked for. Eating out and notes have no recipe.
	code, got := get(day)
	if code != http.StatusOK || len(got) != 1 || got[0].ID != 2 || !got[0].Leftovers || got[0].RecipeID != "a" || got[0].Name != "Dish <a>" {
		t.Errorf("%d %+v", code, got)
	}
	if _, got := get("/api/meals?from=2026-12-17&to=2026-12-18"); len(got) != 2 {
		t.Errorf("two days: %+v", got)
	}
	for _, q := range []string{"", "?from=2026-12-18", "?from=2026-12-18&to=2026-12-17", "?from=2026-12-01&to=2026-12-30"} {
		if code, _ := get("/api/meals" + q); code != http.StatusBadRequest {
			t.Errorf("%q: %d", q, code)
		}
	}
}

func TestADiaryFindsRecipesThatWereNotPlanned(t *testing.T) {
	s := setup(t)
	token := NewToken()
	if err := s.h.Store.SetReader(context.Background(), "diary", HashToken(token)); err != nil {
		t.Fatal(err)
	}
	b := &browser{s: s}
	get := func(path string, v any) int {
		code, body, _ := b.do("GET", path, nil, "Authorization", "Bearer "+token)
		_ = json.Unmarshal([]byte(body), v)
		return code
	}
	for _, path := range []string{"/api/meals/recipes", "/api/meals/recipes/a"} {
		if code, _, _ := b.do("GET", path, nil); code != http.StatusUnauthorized {
			t.Errorf("%s is open without a token: %d", path, code)
		}
	}
	var list struct{ Recipes []planner.FeedRecipe }
	if code := get("/api/meals/recipes", &list); code != http.StatusOK || len(list.Recipes) != 11 || list.Recipes[0].Name != "Dish <a>" || list.Recipes[0].Ingredients != nil {
		t.Errorf("%d %+v", code, list)
	}
	var one planner.FeedRecipe
	if code := get("/api/meals/recipes/a", &one); code != http.StatusOK || one.ID != "a" || one.Servings != 4 || len(one.Ingredients) != 1 || one.Ingredients[0].Food != "cod" || one.Ingredients[0].N != 1 {
		t.Errorf("%d %+v", code, one)
	}
	if code := get("/api/meals/recipes/gone", &one); code != http.StatusNotFound {
		t.Errorf("a recipe that is not there: %d", code)
	}
}

func TestVersionPage(t *testing.T) {
	s := setup(t)
	b := s.signIn()
	if code, _, _ := b.do("GET", "/version/1", nil); code != http.StatusNotFound {
		t.Error(code)
	}
	if code, _, _ := b.do("POST", "/version/1", url.Values{"answer": {"yes"}}); code != http.StatusNotFound {
		t.Error(code)
	}
	if code, _, _ := b.do("POST", "/week/2026-12-20/versions", url.Values{"slot": {"nope"}, "kind": {"simpler"}}); code != http.StatusBadRequest {
		t.Error(code)
	}
	s.plan[50] = mealie.Entry{ID: 50, Date: "2026-12-21", Type: "dinner", RecipeID: "a"}
	id, err := s.h.Store.SaveVersion(context.Background(), store.Version{RecipeID: "a", Kind: "premade", Week: "2026-12-20", MadeFrom: "1", State: "offered",
		Body: []byte(`{"minutes": 10, "lines": [{"from": -1, "quantity": 1, "unit": "jar", "food": "<b>sauce</b> with egg", "premade": true}], "steps": ["Heat it."]}`)})
	if err != nil {
		t.Fatal(err)
	}
	at := fmt.Sprintf("/version/%d", id)
	if _, body, _ := b.do("GET", "/week/2026-12-20", nil); !strings.Contains(body, `href="`+at+`"`) {
		t.Error("the week doesn't link to it")
	}
	code, body, _ := b.do("GET", at, nil)
	if code != http.StatusOK || strings.Contains(body, "<b>sauce") || !strings.Contains(body, "Use this version") || !strings.Contains(body, "going by the names: egg") {
		t.Error(code, body)
	}
	if code, _, h := b.do("POST", at, url.Values{"answer": {"no"}}); code != http.StatusSeeOther || !strings.HasSuffix(h.Get("Location"), "?m=declined") {
		t.Error(code, h)
	}
	if _, body, _ := b.do("GET", at, nil); strings.Contains(body, "Use this version") {
		t.Error("it can still be used")
	}
}
