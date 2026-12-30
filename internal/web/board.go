package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"meal-planner/internal/mealie"
	"meal-planner/internal/planner"
)

// The week and its recipes for a dashboard, with a read-only token.

func (h *Handler) boardWeek(w http.ResponseWriter, r *http.Request) {
	if !h.reader(w, r) {
		return
	}
	date := r.URL.Query().Get("date")
	if date == "" {
		date = h.Now().Format(dateOnly)
	}
	b, err := h.Planner.Board(r.Context(), date, h.Now())
	h.board(w, b, err)
}

func (h *Handler) boardRecipe(w http.ResponseWriter, r *http.Request) {
	if !h.reader(w, r) {
		return
	}
	q := r.URL.Query()
	b, err := h.Planner.BoardRecipe(r.Context(), r.PathValue("recipe"), q.Get("date"), q.Get("meal"))
	h.board(w, b, err)
}

// feedback takes what people thought of a meal from a dashboard. Its script
// sends it from another site and without a sign-in: the proof in the address is
// the permission, and no cookie is looked at, so any site may read the answer.
func (h *Handler) feedback(w http.ResponseWriter, r *http.Request) {
	headers(w)
	w.Header().Set("Access-Control-Allow-Origin", "*")
	made, err := strconv.ParseFloat(r.PathValue("made"), 64)
	m := planner.MealSaid{Date: r.PathValue("date"), Meal: r.PathValue("meal"), RecipeID: r.PathValue("recipe"), Made: made}
	if err != nil || !h.Planner.FeedbackProof(m, r.PathValue("until"), r.PathValue("proof"), h.Now()) {
		http.Error(w, "this address has expired", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "that couldn't be read", http.StatusBadRequest)
		return
	}
	err = h.Planner.SaveFeedback(r.Context(), m, r.PostForm.Get("liked"), r.PostForm.Get("size"))
	switch {
	case errors.Is(err, planner.ErrFeedback):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case err != nil:
		h.Log.Error("keeping feedback on a meal", "err", err)
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) board(w http.ResponseWriter, v any, err error) {
	switch {
	case errors.Is(err, planner.ErrDate):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, mealie.ErrNotFound):
		http.Error(w, "there is no such recipe", http.StatusNotFound)
	case err != nil:
		h.Log.Error("another app's request", "err", err)
		http.Error(w, "unavailable", http.StatusBadGateway)
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
}
