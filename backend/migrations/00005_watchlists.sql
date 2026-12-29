-- +goose Up
CREATE TABLE watchlists (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       text NOT NULL CHECK (name = btrim(name) AND length(name) BETWEEN 1 AND 40),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX watchlists_name_unique ON watchlists (user_id, lower(name));

CREATE TABLE watchlist_stocks (
    watchlist_id uuid NOT NULL REFERENCES watchlists (id) ON DELETE CASCADE,
    symbol       text NOT NULL REFERENCES stocks (symbol),
    added_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (watchlist_id, symbol)
);

-- +goose Down
DROP TABLE watchlist_stocks;
DROP TABLE watchlists;
