-- The entries this service made in Mealie's plan. written is a hash of the
-- entry: one that no longer matches was changed by a person, and is left
-- alone from then on.
CREATE TABLE plan_entries (
    week_start  DATE NOT NULL,
    slot        TEXT NOT NULL, -- "tue-dinner", "wed-leftovers", "sun-batch"
    entry_id    BIGINT NOT NULL,
    recipe_id   TEXT NOT NULL DEFAULT '',
    written     TEXT NOT NULL,
    why         TEXT NOT NULL DEFAULT '',
    requested   BOOLEAN NOT NULL DEFAULT false, -- someone asked for it: a new draft keeps it
    PRIMARY KEY (week_start, slot)
);

-- How the last draft of a week went.
CREATE TABLE drafts (
    week_start  DATE PRIMARY KEY,
    meals       INT NOT NULL,
    by_model    BOOLEAN NOT NULL,
    remark      TEXT NOT NULL DEFAULT '',
    made_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Posts seen on recipe sites, so none is looked at twice.
--   skipped   not a main course, not importable, or not a good fit
--   offered   imported into Mealie, on trial
--   kept      it stayed in a week's plan
--   rejected  it was swapped out: never planned again by this service
CREATE TABLE suggestions (
    url         TEXT PRIMARY KEY,
    title       TEXT NOT NULL,
    recipe_id   TEXT NOT NULL DEFAULT '',
    slug        TEXT NOT NULL DEFAULT '',
    state       TEXT NOT NULL CHECK (state IN ('skipped', 'offered', 'kept', 'rejected')),
    seen_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- The household's settings, as JSON; no row = the defaults.
CREATE TABLE settings (
    id     BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    value  JSONB NOT NULL
);

-- Sign-in to the web page. argon2id in the PHC format; NULL: can't sign in.
ALTER TABLE people ADD COLUMN password_hash TEXT;

-- Only the SHA-256 of a session token is stored.
CREATE TABLE sessions (
    token_hash  BYTEA PRIMARY KEY,
    person_id   BIGINT NOT NULL REFERENCES people(id) ON DELETE CASCADE,
    csrf        TEXT NOT NULL,
    seen_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at  TIMESTAMPTZ NOT NULL
);

-- Read-only tokens for other systems (Home Assistant); only the SHA-256.
CREATE TABLE readers (
    name        TEXT PRIMARY KEY,
    token_hash  BYTEA NOT NULL UNIQUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
