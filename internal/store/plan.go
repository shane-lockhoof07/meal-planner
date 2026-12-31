package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// PlanEntry is a meal plan entry this service made.
type PlanEntry struct {
	Slot     string
	EntryID  int64
	RecipeID string
	Written  string // a fingerprint of what was written
	Why      string
	// Requested: it answers a request, which is ticked by now, so a new
	// draft has to keep it.
	Requested bool
}

func (s *Store) PlanEntries(ctx context.Context, week string) (map[string]PlanEntry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT slot, entry_id, recipe_id, written, why, requested FROM plan_entries WHERE week_start = $1::date`, week)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]PlanEntry{}
	for rows.Next() {
		var e PlanEntry
		if err := rows.Scan(&e.Slot, &e.EntryID, &e.RecipeID, &e.Written, &e.Why, &e.Requested); err != nil {
			return nil, err
		}
		out[e.Slot] = e
	}
	return out, rows.Err()
}

func (s *Store) SavePlanEntry(ctx context.Context, week string, e PlanEntry) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO plan_entries (week_start, slot, entry_id, recipe_id, written, why, requested)
		VALUES ($1::date, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (week_start, slot) DO UPDATE SET entry_id = $3, recipe_id = $4, written = $5, why = $6, requested = $7`,
		week, e.Slot, e.EntryID, e.RecipeID, e.Written, e.Why, e.Requested)
	return err
}

func (s *Store) ForgetPlanEntry(ctx context.Context, week, slot string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM plan_entries WHERE week_start = $1::date AND slot = $2`, week, slot)
	return err
}

type Draft struct {
	Meals   int
	ByModel bool
	Remark  string
	MadeAt  time.Time
}

func (s *Store) SaveDraft(ctx context.Context, week string, d Draft) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO drafts (week_start, meals, by_model, remark) VALUES ($1::date, $2, $3, $4)
		ON CONFLICT (week_start) DO UPDATE SET meals = $2, by_model = $3, remark = $4, made_at = now()`, week, d.Meals, d.ByModel, d.Remark)
	return err
}

// Draft returns how the week's last draft went, or ErrNotFound.
func (s *Store) Draft(ctx context.Context, week string) (Draft, error) {
	var d Draft
	err := s.db.QueryRowContext(ctx, `SELECT meals, by_model, remark, made_at FROM drafts WHERE week_start = $1::date`, week).
		Scan(&d.Meals, &d.ByModel, &d.Remark, &d.MadeAt)
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}

// Suggestion is a recipe found on a site.
type Suggestion struct {
	URL, Title, RecipeID, Slug, State string
}

func (s *Store) Suggestions(ctx context.Context) ([]Suggestion, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT url, title, recipe_id, slug, state FROM suggestions ORDER BY seen_at, url`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Suggestion
	for rows.Next() {
		var x Suggestion
		if err := rows.Scan(&x.URL, &x.Title, &x.RecipeID, &x.Slug, &x.State); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Store) SaveSuggestion(ctx context.Context, x Suggestion) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO suggestions (url, title, recipe_id, slug, state) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (url) DO UPDATE SET title = $2, recipe_id = $3, slug = $4, state = $5`, x.URL, x.Title, x.RecipeID, x.Slug, x.State)
	return err
}

// LoadSettings reads the saved settings into v, which keeps its defaults for
// whatever isn't saved.
func (s *Store) LoadSettings(ctx context.Context, v any) error {
	_, err := s.SettingsRev(ctx, v)
	return err
}

// neverSaved is the revision of settings that nobody has saved yet.
const neverSaved = "none"

// SettingsRev is LoadSettings, and which revision they are. That goes by what
// is stored, so it also changes when an older version of the planner saves.
func (s *Store) SettingsRev(ctx context.Context, v any) (rev string, err error) {
	var raw []byte
	err = s.db.QueryRowContext(ctx, `SELECT value, md5(value::text) FROM settings`).Scan(&raw, &rev)
	if errors.Is(err, sql.ErrNoRows) {
		return neverSaved, nil
	}
	if err != nil {
		return "", err
	}
	return rev, json.Unmarshal(raw, v)
}

// ReplaceSettings saves settings that were made from a revision. False: they
// have been saved since, and nothing is changed.
func (s *Store) ReplaceSettings(ctx context.Context, v any, rev string) (bool, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return false, err
	}
	q, args := `UPDATE settings SET value = $1 WHERE md5(value::text) = $2`, []any{string(raw), rev}
	if rev == neverSaved {
		q, args = `INSERT INTO settings (value) VALUES ($1) ON CONFLICT (id) DO NOTHING`, args[:1]
	}
	res, err := s.db.ExecContext(ctx, q, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (s *Store) SaveSettings(ctx context.Context, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO settings (value) VALUES ($1) ON CONFLICT (id) DO UPDATE SET value = $1`, string(raw))
	return err
}

// ---- the web page

// SetPassword saves a password hash and signs the person out everywhere.
func (s *Store) SetPassword(ctx context.Context, personID int64, hash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op once committed
	if _, err := tx.ExecContext(ctx, `UPDATE people SET password_hash = $2 WHERE id = $1`, personID, hash); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE person_id = $1`, personID); err != nil {
		return err
	}
	return tx.Commit()
}

// PasswordHash returns an active person and their password hash ("" if none).
func (s *Store) PasswordHash(ctx context.Context, name string) (Person, string, error) {
	var p Person
	var hash string
	err := s.db.QueryRowContext(ctx, `SELECT id, name, active, COALESCE(ntfy_topic_sealed, ''), COALESCE(password_hash, '')
		FROM people WHERE lower(name) = lower($1) AND active`, name).Scan(&p.ID, &p.Name, &p.Active, &p.NtfySealed, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return p, "", ErrNotFound
	}
	return p, hash, err
}

func (s *Store) CreateSession(ctx context.Context, hash []byte, personID int64, csrf string, expires time.Time) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < now()`); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, person_id, csrf, expires_at) VALUES ($1, $2, $3, $4)`,
		hash, personID, csrf, expires)
	return err
}

// Session finds a live session, used within idle, and records the use.
func (s *Store) Session(ctx context.Context, hash []byte, idle time.Duration) (Person, string, error) {
	var p Person
	var csrf string
	err := s.db.QueryRowContext(ctx, `UPDATE sessions se SET seen_at = now() FROM people p
		WHERE se.token_hash = $1 AND p.id = se.person_id AND se.expires_at > now()
		  AND se.seen_at > now() - make_interval(secs => $2) AND p.active AND p.password_hash IS NOT NULL
		RETURNING p.id, p.name, se.csrf`, hash, idle.Seconds()).Scan(&p.ID, &p.Name, &csrf)
	if errors.Is(err, sql.ErrNoRows) {
		return p, "", ErrNotFound
	}
	return p, csrf, err
}

func (s *Store) DeleteSession(ctx context.Context, hash []byte) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = $1`, hash)
	return err
}

// SetReader makes or replaces a read-only token.
func (s *Store) SetReader(ctx context.Context, name string, hash []byte) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO readers (name, token_hash) VALUES ($1, $2)
		ON CONFLICT (name) DO UPDATE SET token_hash = $2, created_at = now()`, name, hash)
	return err
}

func (s *Store) ReaderKnown(ctx context.Context, hash []byte) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM readers WHERE token_hash = $1)`, hash).Scan(&ok)
	return ok, err
}
