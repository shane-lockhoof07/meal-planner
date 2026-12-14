-- People who get the notifications.
CREATE TABLE people (
    id                 BIGSERIAL PRIMARY KEY,
    name               TEXT NOT NULL UNIQUE,
    active             BOOLEAN NOT NULL DEFAULT true,
    -- The topic name is the secret; sealed with the master key.
    ntfy_topic_sealed  TEXT,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- The household's connections to other services (vikunja, later mealie).
-- Tokens are sealed with the master key.
CREATE TABLE connections (
    service       TEXT PRIMARY KEY,
    token_sealed  TEXT NOT NULL,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One row per notification that went out: a person gets each kind once per
-- planned week, whatever restarts or retries happen.
CREATE TABLE notices (
    person_id   BIGINT NOT NULL REFERENCES people(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL,
    week_start  DATE NOT NULL,
    sent_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (person_id, kind, week_start)
);
