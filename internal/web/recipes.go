package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
	"meal-planner/internal/planner"
)

// The recipes: looking through them, adding one, planning one, and changing
// one for good.

const importWait = 100 * time.Second

func (h *Handler) recipes(w http.ResponseWriter, r *http.Request, s *session) {
	h.showRecipes(w, r, s, http.StatusOK, recipeProblems[r.URL.Query().Get("e")])
}

var recipeProblems = map[string]string{
	"none":   "There was no recipe on that page that Mealie could read. Nothing was added.",
	"import": "That couldn't be added. Is the address right, and is Mealie up?",
	"plan":   "That couldn't be planned. Is the recipe still in Mealie?",
	"undo":   "That edit can't be undone any more: the recipe has changed since.",
	"failed": "That didn't work. Is Mealie up?",
}

func (h *Handler) showRecipes(w http.ResponseWriter, r *http.Request, s *session, status int, problem string) {
	p := h.page(s, "Recipes")
	p.Query, p.Error = strings.Join(strings.Fields(r.URL.Query().Get("q")), " "), problem
	var err error
	if p.Cards, err = h.Planner.FindRecipes(r.Context(), p.Query); err != nil {
		h.Log.Error("listing recipes", "err", err)
		p.Error, status = "The recipes can't be read from Mealie right now.", http.StatusBadGateway
	}
	h.render(w, status, "recipes", p)
}

func (h *Handler) importRecipe(w http.ResponseWriter, r *http.Request, _ *session) {
	ctx, cancel := context.WithTimeout(r.Context(), importWait)
	defer cancel()
	id, err := h.Planner.ImportRecipe(ctx, r.PostForm.Get("url"))
	if err != nil {
		h.Log.Error("importing a recipe", "err", err)
		e := "import"
		if errors.Is(err, planner.ErrNoRecipe) {
			e = "none"
		}
		h.redirect(w, r, "/recipes?e="+e, http.StatusSeeOther)
		return
	}
	h.redirect(w, r, recipePath(id)+"?m=imported", http.StatusSeeOther)
}

func recipePath(id string) string { return "/recipe/" + url.PathEscape(id) }

// noRecipe answers for one that can't be read. True: it did.
func (h *Handler) noRecipe(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, mealie.ErrNotFound):
		http.Error(w, "There is no such recipe.", http.StatusNotFound)
	default:
		h.Log.Error("reading a recipe", "err", err)
		http.Error(w, "The recipe can't be read from Mealie right now.", http.StatusBadGateway)
	}
	return true
}

func (h *Handler) recipe(w http.ResponseWriter, r *http.Request, s *session) {
	v, err := h.Planner.Recipe(r.Context(), r.PathValue("recipe"))
	if h.noRecipe(w, err) {
		return
	}
	p := h.page(s, v.Name)
	p.Notice, p.Error = notices[r.URL.Query().Get("m")], recipeProblems[r.URL.Query().Get("e")]
	if v.Main {
		if v.Plan, err = h.Planner.PlanOptions(r.Context(), h.Now()); err != nil {
			h.Log.Error("reading the weeks to plan a recipe", "err", err) // it can still be read and cooked
		}
	}
	if p.Settings, err = h.Planner.Settings(r.Context()); err != nil {
		h.Log.Error("reading settings", "err", err)
	}
	p.Recipe = &v
	h.render(w, http.StatusOK, "recipe", p)
}

func (h *Handler) planRecipe(w http.ResponseWriter, r *http.Request, _ *session) {
	id := r.PathValue("recipe")
	week, slot, _ := strings.Cut(r.PostForm.Get("when"), "/")
	if d, err := time.Parse(dateOnly, week); err != nil || h.ended(d) || plan.SlotIndex(slot) < 0 {
		http.Error(w, "There is no such meal here.", http.StatusBadRequest)
		return
	}
	if err := h.Planner.SetMeal(r.Context(), week, slot, id, ""); err != nil {
		h.Log.Error("planning a recipe", "err", err)
		h.redirect(w, r, recipePath(id)+"?e=plan", http.StatusSeeOther)
		return
	}
	h.redirect(w, r, "/week/"+week+"?m=swapped", http.StatusSeeOther)
}

func (h *Handler) editRecipe(w http.ResponseWriter, r *http.Request, s *session) {
	x, err := h.Planner.RecipeText(r.Context(), r.PathValue("recipe"))
	if h.noRecipe(w, err) {
		return
	}
	p := h.page(s, "Edit "+x.Name)
	p.Text = &x
	h.render(w, http.StatusOK, "edit", p)
}

func (h *Handler) saveRecipe(w http.ResponseWriter, r *http.Request, s *session) {
	f, id := r.PostForm, r.PathValue("recipe")
	if f.Get("undo") != "" {
		to := "?m=edit-undone"
		if err := h.Planner.UndoEdit(r.Context(), id); err != nil {
			h.Log.Error("undoing an edit", "err", err)
			if to = "?e=failed"; errors.Is(err, planner.ErrStale) || errors.Is(err, planner.ErrGone) {
				to = "?e=undo"
			}
		}
		h.redirect(w, r, recipePath(id)+to, http.StatusSeeOther)
		return
	}
	x := planner.RecipeText{ID: id, Name: strings.TrimSpace(f.Get("name")), Ingredients: f.Get("ingredients"), Steps: f.Get("steps"),
		Servings: strings.TrimSpace(f.Get("servings")), Minutes: strings.TrimSpace(f.Get("minutes")), Rev: f.Get("rev")}
	err := h.Planner.EditRecipe(r.Context(), x)
	if err == nil {
		h.redirect(w, r, recipePath(id)+"?m=edited", http.StatusSeeOther)
		return
	}
	// What they typed stays in the form.
	p, status := h.page(s, "Edit "+x.Name), http.StatusBadGateway
	p.Text = &x
	switch {
	case errors.Is(err, planner.ErrBadEdit):
		status, p.Error = http.StatusBadRequest, strings.ToUpper(err.Error()[:1])+err.Error()[1:]+"."
	case errors.Is(err, planner.ErrStale):
		status, p.Error = http.StatusConflict, "Not saved: somebody changed the recipe since you opened it. Your text is below; copy what you need and open the recipe again."
	default:
		h.Log.Error("editing a recipe", "err", err)
		p.Error = "It couldn't be saved to Mealie. Your text is below: try again in a moment."
	}
	h.render(w, status, "edit", p)
}

// PictureContext is what a picture's proof is for; see picture.
const PictureContext = "picture"

// picture passes a recipe's picture on from Mealie. Another system's page,
// such as a dashboard, can't sign in for one: its links carry a proof (k)
// that this service made them.
func (h *Handler) picture(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("recipe")
	show := func(w http.ResponseWriter, r *http.Request, _ *session) {
		b, kind, err := h.Planner.Picture(r.Context(), id, r.URL.Query().Get("large") != "")
		if errors.Is(err, mealie.ErrNotFound) {
			http.Error(w, "There is no picture.", http.StatusNotFound)
			return
		}
		if err != nil {
			h.Log.Error("reading a picture", "err", err)
			http.Error(w, "unavailable", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", kind)
		if r.URL.Query().Get("v") != "" { // another picture gets another address
			w.Header().Set("Cache-Control", "private, max-age=2592000")
		}
		_, _ = w.Write(b)
	}
	if h.Planner.Keys.Signed(PictureContext, id, r.URL.Query().Get("k")) {
		headers(w)
		show(w, r, nil)
		return
	}
	h.auth(show)(w, r)
}
