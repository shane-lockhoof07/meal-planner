-- A meal while it's being cooked: what was swapped tonight, and the questions
-- asked on the way. The recipe itself stays as it is.
CREATE TABLE cooking (
    cook_date   DATE NOT NULL,
    meal        TEXT NOT NULL CHECK (meal IN ('lunch', 'dinner', 'now')), -- now: not from the plan
    recipe_id   TEXT NOT NULL,
    body        JSONB NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (cook_date, meal, recipe_id)
);
