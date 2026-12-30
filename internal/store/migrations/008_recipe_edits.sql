-- A recipe as it was before somebody last edited it here, to put it back.
CREATE TABLE recipe_edits (
    recipe_id  TEXT PRIMARY KEY,
    before     JSONB NOT NULL, -- the fields that were changed, as Mealie had them
    after      TEXT NOT NULL,  -- a hash of the recipe as it was saved: undo only while it's still that
    made_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
