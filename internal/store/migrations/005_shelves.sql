-- The shop the household buys at, for aisles and prices. One row at most.
CREATE TABLE shop (
    id           BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    location_id  TEXT NOT NULL,
    name         TEXT NOT NULL
);

-- What was found for a food at a shop, so it isn't looked up every time. An
-- empty product: the shop has nothing that fits.
CREATE TABLE shelf_finds (
    location_id  TEXT NOT NULL,
    food         TEXT NOT NULL,
    found        JSONB NOT NULL,
    looked_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (location_id, food)
);
