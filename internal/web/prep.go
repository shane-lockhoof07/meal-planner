package web

import (
	"errors"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
)

// What a recipe needs started ahead, to look over and correct.

type prepRow struct{ What, Hours string }

const spareRows = 2

func (h *Handler) prep(w http.ResponseWriter, r *http.Request, s *session) {
	h.showPrep(w, r, s, http.StatusOK, r.URL.Query().Get("week"), nil, "")
}

func (h *Handler) showPrep(w http.ResponseWriter, r *http.Request, s *session, status int, week string, rows []prepRow, problem string) {
	v, err := h.Planner.RecipePrep(r.Context(), r.PathValue("recipe"))
	if errors.Is(err, mealie.ErrNotFound) {
		http.Error(w, "There is no such recipe.", http.StatusNotFound)
		return
	}
	if err != nil {
		h.Log.Error("reading what a recipe needs ahead", "err", err)
		http.Error(w, "The recipe can't be read from Mealie right now.", http.StatusBadGateway)
		return
	}
	if rows == nil {
		for _, x := range v.List {
			rows = append(rows, prepRow{x.What, strconv.FormatFloat(math.Round(float64(x.Wait)/60*100)/100, 'f', -1, 64)})
		}
		rows = append(rows, make([]prepRow, spareRows)...)
	}
	p := h.page(s, v.Name)
	if _, err := time.Parse(dateOnly, week); err == nil {
		p.Week = week
	}
	p.Prep, p.PrepRows, p.Error = &v, rows, problem
	h.render(w, status, "prep", p)
}

func (h *Handler) savePrep(w http.ResponseWriter, r *http.Request, s *session) {
	f := r.PostForm
	list, rows := []plan.Prep{}, []prepRow{}
	bad := false
	for i, what := range f["what"] {
		row := prepRow{What: strings.TrimSpace(what)}
		if i < len(f["hours"]) {
			row.Hours = strings.TrimSpace(f["hours"][i])
		}
		rows = append(rows, row)
		if row.What == "" {
			continue
		}
		hours, err := strconv.ParseFloat(row.Hours, 64)
		if err != nil || !(hours > 0 && hours <= 72) {
			bad = true
			continue
		}
		list = append(list, plan.Prep{What: row.What, Wait: int(math.Round(hours * 60))})
	}
	if bad {
		h.showPrep(w, r, s, http.StatusBadRequest, f.Get("week"), rows, "Not saved: say for each how many hours it waits, at most 72.")
		return
	}
	if f.Get("reset") != "" {
		list = nil
	}
	if err := h.Planner.SetRecipePrep(r.Context(), r.PathValue("recipe"), list); err != nil {
		h.Log.Error("saving what a recipe needs ahead", "err", err)
		h.showPrep(w, r, s, http.StatusBadRequest, f.Get("week"), rows, "That couldn't be saved.")
		return
	}
	if _, err := time.Parse(dateOnly, f.Get("week")); err != nil {
		h.redirect(w, r, "/prep/"+url.PathEscape(r.PathValue("recipe")), http.StatusSeeOther)
		return
	}
	h.redirect(w, r, "/week/"+f.Get("week")+"?m=prep", http.StatusSeeOther)
}
