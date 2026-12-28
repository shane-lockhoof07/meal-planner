package demo

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/vikunja"
)

const (
	requestsID  = 7
	groceriesID = 8
	pageSize    = 50
)

// Start serves stand-ins for Mealie and Vikunja, in memory and on this
// machine only, until ctx ends. Their paths don't overlap, so one address
// does for both.
func Start(ctx context.Context) (url string, err error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	srv := &http.Server{Handler: newServices(), ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(l)
	go func() { <-ctx.Done(); srv.Close() }()
	return "http://" + l.Addr().String(), nil
}

type services struct {
	mu      sync.Mutex
	recipes map[string]mealie.Recipe
	entries map[int64]mealie.Entry
	tasks   map[int64]map[string]any
	next    int64
}

func newServices() http.Handler {
	s := &services{recipes: map[string]mealie.Recipe{}, entries: map[int64]mealie.Entry{}, tasks: map[int64]map[string]any{}}
	for _, r := range recipes() {
		s.recipes[r.ID] = r
	}
	m := http.NewServeMux()
	m.HandleFunc("GET /api/households/mealplans", s.plan)
	m.HandleFunc("POST /api/households/mealplans", s.saveEntry)
	m.HandleFunc("PUT /api/households/mealplans/{id}", s.saveEntry)
	m.HandleFunc("DELETE /api/households/mealplans/{id}", s.deleteEntry)
	m.HandleFunc("GET /api/recipes", s.list)
	m.HandleFunc("GET /api/recipes/{id}", s.recipe)
	m.HandleFunc("PATCH /api/recipes/{id}", s.patchRecipe)
	m.HandleFunc("DELETE /api/recipes/{id}", func(w http.ResponseWriter, r *http.Request) {
		delete(s.recipes, r.PathValue("id"))
		reply(w, map[string]any{})
	})
	m.HandleFunc("POST /api/recipes/{id}/duplicate", s.duplicate)
	m.HandleFunc("GET /api/organizers/tags", none)
	m.HandleFunc("POST /api/organizers/tags", named)
	m.HandleFunc("GET /api/foods", none)
	m.HandleFunc("POST /api/foods", named)
	m.HandleFunc("GET /api/units", func(w http.ResponseWriter, r *http.Request) {
		items := []mealie.Unit{}
		for u := range units {
			items = append(items, mealie.Unit{Name: u})
		}
		reply(w, map[string]any{"items": items})
	})
	m.HandleFunc("GET /api/v1/projects", func(w http.ResponseWriter, r *http.Request) {
		reply(w, []vikunja.Project{{ID: requestsID, Title: "Meal requests"}, {ID: groceriesID, Title: "Groceries"}})
	})
	m.HandleFunc("PUT /api/v1/projects/{project}/tasks", s.saveTask)
	m.HandleFunc("GET /api/v1/tasks", s.openTasks)
	m.HandleFunc("GET /api/v1/tasks/{id}", s.task)
	m.HandleFunc("POST /api/v1/tasks/{id}", s.saveTask)
	m.HandleFunc("DELETE /api/v1/tasks/{id}", s.deleteTask)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		m.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func id(r *http.Request) int64 {
	n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return n
}

// ---- Mealie

func (s *services) plan(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items := []mealie.Entry{}
	for _, e := range s.entries {
		if e.Date >= q.Get("start_date") && e.Date <= q.Get("end_date") {
			items = append(items, e)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	reply(w, map[string]any{"items": items, "total_pages": 1})
}

func (s *services) saveEntry(w http.ResponseWriter, r *http.Request) {
	var e mealie.Entry
	if err := json.NewDecoder(r.Body).Decode(&e); err != nil {
		http.Error(w, "unreadable", http.StatusBadRequest)
		return
	}
	if e.ID = id(r); e.ID == 0 {
		s.next++
		e.ID, e.GroupID, e.UserID = s.next, "demo", "demo"
	} else if _, ok := s.entries[e.ID]; !ok {
		http.NotFound(w, r)
		return
	}
	s.entries[e.ID] = e
	reply(w, e)
}

func (s *services) deleteEntry(w http.ResponseWriter, r *http.Request) {
	delete(s.entries, id(r))
	reply(w, map[string]any{})
}

func (s *services) list(w http.ResponseWriter, r *http.Request) {
	items := []mealie.Recipe{}
	for _, x := range s.recipes {
		x.Ingredients = nil // as Mealie's own list
		items = append(items, x)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	reply(w, map[string]any{"items": items, "total_pages": 1})
}

func (s *services) recipe(w http.ResponseWriter, r *http.Request) {
	x, ok := s.recipes[r.PathValue("id")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	reply(w, x)
}

// The demo has no foods or tags of its own: whatever is asked for is
// made on the spot.
func none(w http.ResponseWriter, r *http.Request) { reply(w, map[string]any{"items": []any{}}) }

func named(w http.ResponseWriter, r *http.Request) {
	var x struct{ Name string }
	_ = json.NewDecoder(r.Body).Decode(&x)
	slug := strings.ReplaceAll(strings.ToLower(x.Name), " ", "-")
	reply(w, map[string]any{"id": slug, "name": x.Name, "slug": slug})
}

func (s *services) duplicate(w http.ResponseWriter, r *http.Request) {
	x, ok := s.recipes[r.PathValue("id")]
	var as struct{ Name string }
	if err := json.NewDecoder(r.Body).Decode(&as); err != nil || !ok {
		http.NotFound(w, r)
		return
	}
	s.next++
	x.ID = fmt.Sprintf("copy-%d", s.next)
	x.Slug, x.Name = x.ID, as.Name
	s.recipes[x.ID] = x
	reply(w, x)
}

func (s *services) patchRecipe(w http.ResponseWriter, r *http.Request) {
	x, ok := s.recipes[r.PathValue("id")]
	x.Ingredients, x.Instructions = nil, nil // sent whole
	if err := json.NewDecoder(r.Body).Decode(&x); err != nil || !ok {
		http.NotFound(w, r)
		return
	}
	x.UpdatedAt = time.Now().Format(time.RFC3339Nano)
	s.recipes[x.ID] = x
	reply(w, x)
}

// ---- Vikunja

func (s *services) saveTask(w http.ResponseWriter, r *http.Request) {
	body := map[string]any{}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "unreadable", http.StatusBadRequest)
		return
	}
	n := id(r)
	if n == 0 {
		project, _ := strconv.ParseInt(r.PathValue("project"), 10, 64)
		s.next++
		n = s.next
		s.tasks[n] = map[string]any{"description": "", "done": false, "project_id": project}
	} else if s.tasks[n] == nil {
		http.NotFound(w, r)
		return
	}
	for k, v := range body {
		s.tasks[n][k] = v
	}
	s.tasks[n]["id"], s.tasks[n]["updated"] = n, time.Now().Format(time.RFC3339)
	reply(w, s.tasks[n])
}

// openTasks knows the one filter the planner uses.
func (s *services) openTasks(w http.ResponseWriter, r *http.Request) {
	var project, page int64
	_, _ = fmt.Sscanf(strings.TrimSpace(r.URL.Query().Get("filter")), "project = %d", &project)
	_, _ = fmt.Sscan(r.URL.Query().Get("page"), &page)
	var ids []int64
	for n, t := range s.tasks {
		if t["done"] != true && fmt.Sprint(t["project_id"]) == fmt.Sprint(project) {
			ids = append(ids, n)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := []any{}
	for i := max(page-1, 0) * pageSize; i < int64(len(ids)) && len(out) < pageSize; i++ {
		out = append(out, s.tasks[ids[i]])
	}
	reply(w, out)
}

func (s *services) task(w http.ResponseWriter, r *http.Request) {
	t := s.tasks[id(r)]
	if t == nil {
		http.NotFound(w, r)
		return
	}
	reply(w, t)
}

func (s *services) deleteTask(w http.ResponseWriter, r *http.Request) {
	delete(s.tasks, id(r))
	reply(w, map[string]any{})
}
