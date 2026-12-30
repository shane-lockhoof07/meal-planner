-- What the household thought of a meal they ate. Kept for good: it's about the
-- recipe as much as about that day.
CREATE TABLE feedback (
    meal_date   DATE NOT NULL,
    meal        TEXT NOT NULL, -- lunch, dinner, side...
    recipe_id   TEXT NOT NULL,
    liked       BOOLEAN,       -- NULL: not said
    size        TEXT NOT NULL DEFAULT '' CHECK (size IN ('', 'small', 'right', 'big')), -- of the servings; '': not said
    made        REAL NOT NULL, -- how much there was, as a share of what the settings asked for
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (meal_date, meal, recipe_id)
);
