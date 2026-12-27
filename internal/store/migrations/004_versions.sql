-- Other versions of a recipe that the model wrote, for people to look over.
--   none      it had nothing worth changing
--   offered   waiting for somebody's answer
--   accepted  made into a recipe of its own in Mealie
--   declined  not wanted; not offered again unless the recipe changes
CREATE TABLE versions (
    id          BIGSERIAL PRIMARY KEY,
    recipe_id   TEXT NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('simpler', 'premade')),
    week_start  DATE NOT NULL, -- the week it was written for
    made_from   TEXT NOT NULL, -- when the recipe was last changed then
    state       TEXT NOT NULL CHECK (state IN ('none', 'offered', 'accepted', 'declined')),
    body        JSONB NOT NULL,
    made_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (recipe_id, kind)
);

-- Which recipe in Mealie is a version of which: the same dish, for planning.
CREATE TABLE recipe_copies (
    copy_id    TEXT PRIMARY KEY,
    recipe_id  TEXT NOT NULL,
    kind       TEXT NOT NULL,
    made_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
