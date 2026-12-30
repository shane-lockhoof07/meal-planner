-- What to start ahead for a recipe, when it isn't only read from its words.
--   model   the model read the recipe as it was then (made_from)
--   person  somebody wrote it down: it stays, whatever the recipe says
CREATE TABLE recipe_prep (
    recipe_id  TEXT PRIMARY KEY,
    source     TEXT NOT NULL CHECK (source IN ('model', 'person')),
    made_from  TEXT NOT NULL,
    body       JSONB NOT NULL,
    read_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- The events this service made in the household's calendar. written is a hash
-- of the event: one that no longer matches was changed by a person, and is
-- left alone from then on. "" = known to be theirs.
CREATE TABLE prep_events (
    week_start  DATE NOT NULL,
    key         TEXT NOT NULL,
    event_id    TEXT NOT NULL,
    written     TEXT NOT NULL,
    PRIMARY KEY (week_start, key)
);
