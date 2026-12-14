-- The tasks this service made on the grocery list. written is a hash of what
-- it wrote: a task that no longer matches was changed by a person, and is
-- left alone from then on.
CREATE TABLE grocery_items (
    week_start  DATE NOT NULL,
    key         TEXT NOT NULL,
    task_id     BIGINT NOT NULL,
    written     TEXT NOT NULL,
    PRIMARY KEY (week_start, key)
);

-- A scheduled step that finished for a week, and how many items it made.
CREATE TABLE runs (
    kind         TEXT NOT NULL,
    week_start   DATE NOT NULL,
    items        INT NOT NULL,
    finished_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (kind, week_start)
);
