package web

import (
	"encoding/json"
	"errors"
	"net/http"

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
