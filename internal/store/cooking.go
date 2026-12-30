package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// cookingKept is how long a cooked meal's swaps and questions stay.
const cookingKept = "60 days"

// Cooking reads what was changed and asked while cooking a meal.
func (s *Store) Cooking(ctx context.Context, date, meal, recipeID string) (json.RawMessage, error) {
	var b json.RawMessage
	err := s.db.QueryRowContext(ctx, `SELECT body FROM cooking WHERE cook_date = $1::date AND meal = $2 AND recipe_id = $3`, date, meal, recipeID).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return b, err
}

// SaveCooking keeps it, and lets go of what is long eaten.
func (s *Store) SaveCooking(ctx context.Context, date, meal, recipeID string, body json.RawMessage) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO cooking (cook_date, meal, recipe_id, body) VALUES ($1::date, $2, $3, $4)
		ON CONFLICT (cook_date, meal, recipe_id) DO UPDATE SET body = $4, updated_at = now()`, date, meal, recipeID, string(body)); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM cooking WHERE updated_at < now() - $1::interval`, cookingKept)
	return err
}
