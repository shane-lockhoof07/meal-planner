package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// RecipeEdit is what an edit replaced, and what it left behind.
type RecipeEdit struct {
	Before json.RawMessage
	After  string
}

func (s *Store) RecipeEdit(ctx context.Context, recipeID string) (RecipeEdit, error) {
	var x RecipeEdit
	err := s.db.QueryRowContext(ctx, `SELECT before, after FROM recipe_edits WHERE recipe_id = $1`, recipeID).Scan(&x.Before, &x.After)
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	return x, err
}

func (s *Store) SaveRecipeEdit(ctx context.Context, recipeID string, x RecipeEdit) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO recipe_edits (recipe_id, before, after) VALUES ($1, $2, $3)
		ON CONFLICT (recipe_id) DO UPDATE SET before = $2, after = $3, made_at = now()`, recipeID, string(x.Before), x.After)
	return err
}

func (s *Store) ForgetRecipeEdit(ctx context.Context, recipeID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM recipe_edits WHERE recipe_id = $1`, recipeID)
	return err
}
