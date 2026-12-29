-- +goose Up
ALTER TABLE market_state ADD COLUMN next_tick_at timestamptz NOT NULL DEFAULT now();

CREATE TABLE market_ticks (
    symbol       text NOT NULL REFERENCES stocks (symbol),
    simulated_at timestamptz NOT NULL,
    side         text NOT NULL CHECK (side IN ('BUY', 'SELL')),
    price        numeric(14, 2) NOT NULL CHECK (price > 0),
    quantity     bigint NOT NULL CHECK (quantity > 0),
    PRIMARY KEY (symbol, simulated_at)
);

-- +goose Down
DROP TABLE market_ticks;
ALTER TABLE market_state DROP COLUMN next_tick_at;
