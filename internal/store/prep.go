package store

import (
	"context"
	"encoding/json"
)

// RecipePrep is what to start ahead for a recipe, by the model or a person.
type RecipePrep struct {
	Source   string // model | person
	MadeFrom string // the recipe's updatedAt then
	Body     json.RawMessage
}

func (s *Store) RecipePreps(ctx context.Context) (map[string]RecipePrep, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT recipe_id, source, made_from, body FROM recipe_prep`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]RecipePrep{}
	for rows.Next() {
		var id string
		var x RecipePrep
		if err := rows.Scan(&id, &x.Source, &x.MadeFrom, &x.Body); err != nil {
			return nil, err
		}
		out[id] = x
	}
	return out, rows.Err()
}

// SaveRecipePrep keeps what a person wrote over what the model reads.
func (s *Store) SaveRecipePrep(ctx context.Context, recipeID string, x RecipePrep) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO recipe_prep (recipe_id, source, made_from, body) VALUES ($1, $2, $3, $4)
		ON CONFLICT (recipe_id) DO UPDATE SET source = $2, made_from = $3, body = $4, read_at = now()
		WHERE recipe_prep.source <> 'person' OR $2 = 'person'`, recipeID, x.Source, x.MadeFrom, string(x.Body))
	return err
}

func (s *Store) ForgetRecipePrep(ctx context.Context, recipeID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM recipe_prep WHERE recipe_id = $1`, recipeID)
	return err
}

// PrepEvent is a calendar event this service made.
type PrepEvent struct{ Key, EventID, Written string }

func (s *Store) PrepEvents(ctx context.Context, week string) (map[string]PrepEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, event_id, written FROM prep_events WHERE week_start = $1::date`, week)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]PrepEvent{}
	for rows.Next() {
		var e PrepEvent
		if err := rows.Scan(&e.Key, &e.EventID, &e.Written); err != nil {
			return nil, err
		}
		out[e.Key] = e
	}
	return out, rows.Err()
}

func (s *Store) SavePrepEvent(ctx context.Context, week string, e PrepEvent) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO prep_events (week_start, key, event_id, written) VALUES ($1::date, $2, $3, $4)
		ON CONFLICT (week_start, key) DO UPDATE SET event_id = $3, written = $4`, week, e.Key, e.EventID, e.Written)
	return err
}

func (s *Store) ForgetPrepEvent(ctx context.Context, week, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM prep_events WHERE week_start = $1::date AND key = $2`, week, key)
	return err
}

// ForgetPrepEvents: the calendar they were in is gone.
func (s *Store) ForgetPrepEvents(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM prep_events`)
	return err
}
