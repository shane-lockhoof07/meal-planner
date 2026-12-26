package planner

import (
	"context"
	"errors"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/store"
)

// Every write to a week notes how to take it back, before anybody knows
// whether it worked: a reply can get lost after Mealie saved the entry.

// ErrUnsure: a change failed, and so did putting back some of it.
var ErrUnsure = errors.New("the week may be partly changed")

func (p *Planner) updateEntry(ctx context.Context, w *week, old, e mealie.Entry) (mealie.Entry, error) {
	w.undo = append(w.undo, func(ctx context.Context) error {
		_, err := p.Mealie.UpdateEntry(ctx, w.token, old)
		return unlessGone(err)
	})
	return p.Mealie.UpdateEntry(ctx, w.token, e)
}

func (p *Planner) createEntry(ctx context.Context, w *week, e mealie.Entry) (mealie.Entry, error) {
	got, err := p.Mealie.CreateEntry(ctx, w.token, e)
	if err == nil {
		w.undo = append(w.undo, func(ctx context.Context) error {
			return unlessGone(p.Mealie.DeleteEntry(ctx, w.token, got.ID))
		})
		return got, nil
	}
	// It may be there all the same, under a number nobody told us.
	w.undo = append(w.undo, func(ctx context.Context) error {
		known := map[int64]bool{}
		for _, x := range w.all {
			known[x.ID] = true
		}
		there, err := p.Mealie.Plan(ctx, w.token, e.Date, e.Date)
		if err != nil {
			return err
		}
		for _, x := range there {
			if !known[x.ID] && entryPrint(x) == entryPrint(e) {
				return unlessGone(p.Mealie.DeleteEntry(ctx, w.token, x.ID))
			}
		}
		return nil
	})
	return got, err
}

// deleteEntry removes an entry the planner made; m is its record.
func (p *Planner) deleteEntry(ctx context.Context, w *week, old mealie.Entry, m store.PlanEntry) error {
	err := p.Mealie.DeleteEntry(ctx, w.token, old.ID)
	if errors.Is(err, mealie.ErrNotFound) {
		return nil // somebody else removed it: it stays removed
	}
	w.undo = append(w.undo, func(ctx context.Context) error {
		_, err := p.Mealie.UpdateEntry(ctx, w.token, old)
		if !errors.Is(err, mealie.ErrNotFound) {
			return err // it was never deleted
		}
		again, err := p.Mealie.CreateEntry(ctx, w.token, old)
		if err != nil {
			return err
		}
		m.EntryID = again.ID
		return p.Store.SavePlanEntry(ctx, w.start, m)
	})
	return err
}

// saveRecord keeps what the planner wrote for a slot.
func (p *Planner) saveRecord(ctx context.Context, w *week, e store.PlanEntry) error {
	old, had := w.made[e.Slot]
	w.undo = append(w.undo, func(ctx context.Context) error {
		if had {
			return p.Store.SavePlanEntry(ctx, w.start, old)
		}
		return p.Store.ForgetPlanEntry(ctx, w.start, e.Slot)
	})
	return p.Store.SavePlanEntry(ctx, w.start, e)
}

// putBack takes back what was written to the week since it was read, the
// last first, and returns the error to report for why.
func (p *Planner) putBack(ctx context.Context, w *week, why error) error {
	// The request may be over; the week still has to be whole.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	for i := len(w.undo) - 1; i >= 0; i-- {
		if err := w.undo[i](ctx); err != nil {
			p.Log.Error("putting the week back", "err", err)
			why = errors.Join(ErrUnsure, why)
		}
	}
	w.undo = nil
	return why
}

func unlessGone(err error) error {
	if errors.Is(err, mealie.ErrNotFound) {
		return nil
	}
	return err
}
