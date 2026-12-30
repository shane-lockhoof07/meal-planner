// Package store is the planner's Postgres: people, connections and what was sent.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "github.com/lib/pq"
)

var ErrNotFound = errors.New("not found")

type Store struct{ db *sql.DB }

// Open connects and applies any pending migrations.
func Open(ctx context.Context, url string) (*Store, error) {
	db, err := sql.Open("postgres", url)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(30 * time.Minute)
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := db.PingContext(pctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("connecting to the database: %w", err)
	}
	if err := Migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error                   { return s.db.Close() }
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

type Person struct {
	ID         int64
	Name       string
	Active     bool
	NtfySealed string // "" = no notifications
}

func (s *Store) AddPerson(ctx context.Context, name string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `INSERT INTO people (name) VALUES ($1) RETURNING id`, name).Scan(&id)
	return id, err
}

func (s *Store) People(ctx context.Context) ([]Person, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, active, COALESCE(ntfy_topic_sealed, '') FROM people ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Person
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.ID, &p.Name, &p.Active, &p.NtfySealed); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) PersonByName(ctx context.Context, name string) (Person, error) {
	var p Person
	err := s.db.QueryRowContext(ctx, `SELECT id, name, active, COALESCE(ntfy_topic_sealed, '') FROM people WHERE name = $1`, name).
		Scan(&p.ID, &p.Name, &p.Active, &p.NtfySealed)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// SetNtfyTopic saves the sealed topic; "" turns the notifications off.
func (s *Store) SetNtfyTopic(ctx context.Context, personID int64, sealed string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE people SET ntfy_topic_sealed = NULLIF($2, '') WHERE id = $1`, personID, sealed)
	return err
}

func (s *Store) SetConnection(ctx context.Context, service, sealed string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO connections (service, token_sealed) VALUES ($1, $2)
		ON CONFLICT (service) DO UPDATE SET token_sealed = $2, updated_at = now()`, service, sealed)
	return err
}

// Connection returns the sealed token for a service, or ErrNotFound.
func (s *Store) Connection(ctx context.Context, service string) (string, error) {
	var t string
	err := s.db.QueryRowContext(ctx, `SELECT token_sealed FROM connections WHERE service = $1`, service).Scan(&t)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return t, err
}

// Waiting lists the active people with a topic who haven't had this notice
// for the week starting on week (YYYY-MM-DD).
func (s *Store) Waiting(ctx context.Context, kind, week string) ([]Person, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, active, ntfy_topic_sealed FROM people p
		WHERE active AND ntfy_topic_sealed IS NOT NULL AND NOT EXISTS
		  (SELECT 1 FROM notices n WHERE n.person_id = p.id AND n.kind = $1 AND n.week_start = $2::date)
		ORDER BY id`, kind, week)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Person
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.ID, &p.Name, &p.Active, &p.NtfySealed); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) MarkSent(ctx context.Context, personID int64, kind, week string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO notices (person_id, kind, week_start) VALUES ($1, $2, $3::date)
		ON CONFLICT DO NOTHING`, personID, kind, week)
	return err
}

// ResetForTests empties every table. It refuses a database whose name doesn't
// contain "test" or "ci", so a mistyped TEST_DATABASE_URL can't wipe real data.
func ResetForTests(ctx context.Context, s *Store) error {
	var name string
	if err := s.db.QueryRowContext(ctx, `SELECT current_database()`).Scan(&name); err != nil {
		return err
	}
	if !strings.Contains(name, "test") && name != "ci" {
		return errors.New("refusing to reset database " + name + ": not a test database")
	}
	_, err := s.db.ExecContext(ctx, `TRUNCATE people, connections, notices, grocery_items, runs,
		plan_entries, drafts, suggestions, settings, sessions, readers, versions, recipe_copies, shop, shelf_finds, recipe_prep, prep_events, cooking, recipe_edits, feedback RESTART IDENTITY CASCADE`)
	return err
}
