package store

import (
	"context"
	"database/sql"
	"errors"
)

type GroceryItem struct {
	Key     string
	TaskID  int64
	Written string // a fingerprint of what was written
}

func (s *Store) GroceryItems(ctx context.Context, week string) (map[string]GroceryItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, task_id, written FROM grocery_items WHERE week_start = $1::date`, week)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]GroceryItem{}
	for rows.Next() {
		var g GroceryItem
		if err := rows.Scan(&g.Key, &g.TaskID, &g.Written); err != nil {
			return nil, err
		}
		out[g.Key] = g
	}
	return out, rows.Err()
}

func (s *Store) SaveGroceryItem(ctx context.Context, week string, g GroceryItem) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO grocery_items (week_start, key, task_id, written) VALUES ($1::date, $2, $3, $4)
		ON CONFLICT (week_start, key) DO UPDATE SET task_id = $3, written = $4`, week, g.Key, g.TaskID, g.Written)
	return err
}

// GroceryTaskKnown reports whether a task was made for any week.
func (s *Store) GroceryTaskKnown(ctx context.Context, taskID int64) (bool, error) {
	var known bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM grocery_items WHERE task_id = $1)`, taskID).Scan(&known)
	return known, err
}

func (s *Store) ForgetGroceryItem(ctx context.Context, week, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM grocery_items WHERE week_start = $1::date AND key = $2`, week, key)
	return err
}

// FinishRun records a scheduled step as done for the week.
func (s *Store) FinishRun(ctx context.Context, kind, week string, items int) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO runs (kind, week_start, items) VALUES ($1, $2::date, $3)
		ON CONFLICT (kind, week_start) DO UPDATE SET items = $3, finished_at = now()`, kind, week, items)
	return err
}

// Run returns how many items a finished step made; done is false if it hasn't.
func (s *Store) Run(ctx context.Context, kind, week string) (items int, done bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT items FROM runs WHERE kind = $1 AND week_start = $2::date`, kind, week).Scan(&items)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return items, err == nil, err
}
