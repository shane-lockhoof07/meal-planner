package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Shop is where the household buys: for now one of Kroger's stores.
type Shop struct{ LocationID, Name string }

func (s *Store) Shop(ctx context.Context) (Shop, error) {
	var x Shop
	err := s.db.QueryRowContext(ctx, `SELECT location_id, name FROM shop`).Scan(&x.LocationID, &x.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	return x, err
}

func (s *Store) SetShop(ctx context.Context, x Shop) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO shop (location_id, name) VALUES ($1, $2)
		ON CONFLICT (id) DO UPDATE SET location_id = $1, name = $2`, x.LocationID, x.Name)
	return err
}

func (s *Store) ForgetShop(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM shop`)
	return err
}

// ShelfFind is a remembered lookup.
type ShelfFind struct {
	Found    json.RawMessage
	LookedAt time.Time
}

func (s *Store) ShelfFinds(ctx context.Context, locationID string) (map[string]ShelfFind, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT food, found, looked_at FROM shelf_finds WHERE location_id = $1`, locationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]ShelfFind{}
	for rows.Next() {
		var food string
		var f ShelfFind
		if err := rows.Scan(&food, &f.Found, &f.LookedAt); err != nil {
			return nil, err
		}
		out[food] = f
	}
	return out, rows.Err()
}

func (s *Store) SaveShelfFind(ctx context.Context, locationID, food string, found json.RawMessage) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO shelf_finds (location_id, food, found) VALUES ($1, $2, $3)
		ON CONFLICT (location_id, food) DO UPDATE SET found = $3, looked_at = now()`, locationID, food, string(found))
	return err
}
