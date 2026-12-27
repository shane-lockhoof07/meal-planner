package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Version is another version of a recipe, written by the model.
type Version struct {
	ID       int64
	RecipeID string
	Kind     string // simpler | premade
	Week     string
	MadeFrom string // the recipe's updatedAt then
	State    string // none | offered | accepted | declined
	Body     json.RawMessage
}

const versionColumns = `id, recipe_id, kind, to_char(week_start, 'YYYY-MM-DD'), made_from, state, body`

func (s *Store) Versions(ctx context.Context) ([]Version, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+versionColumns+` FROM versions ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Version
	for rows.Next() {
		var v Version
		if err := rows.Scan(&v.ID, &v.RecipeID, &v.Kind, &v.Week, &v.MadeFrom, &v.State, &v.Body); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) Version(ctx context.Context, id int64) (Version, error) {
	var v Version
	err := s.db.QueryRowContext(ctx, `SELECT `+versionColumns+` FROM versions WHERE id = $1`, id).
		Scan(&v.ID, &v.RecipeID, &v.Kind, &v.Week, &v.MadeFrom, &v.State, &v.Body)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	return v, err
}

// SaveVersion keeps the newest version of each kind for a recipe. It gets a
// new id, so an answer to the one it replaces finds nothing.
func (s *Store) SaveVersion(ctx context.Context, v Version) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op once committed
	if _, err := tx.ExecContext(ctx, `DELETE FROM versions WHERE recipe_id = $1 AND kind = $2`, v.RecipeID, v.Kind); err != nil {
		return 0, err
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO versions (recipe_id, kind, week_start, made_from, state, body)
		VALUES ($1, $2, $3::date, $4, $5, $6) RETURNING id`, v.RecipeID, v.Kind, v.Week, v.MadeFrom, v.State, string(v.Body)).Scan(&id); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// AnswerVersion moves a version from one state to another. False: it wasn't
// in that state (any more), so somebody else was first.
func (s *Store) AnswerVersion(ctx context.Context, id int64, from, to string) (bool, error) {
	r, err := s.db.ExecContext(ctx, `UPDATE versions SET state = $3 WHERE id = $1 AND state = $2`, id, from, to)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n == 1, err
}

// RecipeCopies maps the recipes made from a version to the recipe they're of.
func (s *Store) RecipeCopies(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT copy_id, recipe_id FROM recipe_copies`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var c, r string
		if err := rows.Scan(&c, &r); err != nil {
			return nil, err
		}
		out[c] = r
	}
	return out, rows.Err()
}

func (s *Store) SaveRecipeCopy(ctx context.Context, copyID, recipeID, kind string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO recipe_copies (copy_id, recipe_id, kind) VALUES ($1, $2, $3) ON CONFLICT (copy_id) DO NOTHING`, copyID, recipeID, kind)
	return err
}

func (s *Store) ForgetRecipeCopy(ctx context.Context, copyID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM recipe_copies WHERE copy_id = $1`, copyID)
	return err
}
