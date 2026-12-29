-- +goose Up
CREATE TABLE stocks (
    symbol               text PRIMARY KEY CHECK (symbol ~ '^[A-Z][A-Z0-9&-]{0,19}$'),
    name                 text NOT NULL CHECK (name <> ''),
    sector               text NOT NULL CHECK (sector <> ''),
    description          text NOT NULL CHECK (description <> ''),
    tick_size            numeric(6, 2) NOT NULL CHECK (tick_size > 0),
    beta                 numeric(6, 3) NOT NULL CHECK (beta > 0),
    annual_volatility    numeric(6, 4) NOT NULL CHECK (annual_volatility > 0),
    average_daily_volume bigint NOT NULL CHECK (average_daily_volume > 0),
    shares_outstanding   bigint NOT NULL CHECK (shares_outstanding > 0),
    earnings_per_share   numeric(14, 2) NOT NULL,
    book_value_per_share numeric(14, 2) NOT NULL CHECK (book_value_per_share > 0),
    dividend_per_share   numeric(14, 2) NOT NULL CHECK (dividend_per_share >= 0),
    debt_to_equity       numeric(8, 2) NOT NULL CHECK (debt_to_equity >= 0)
);
CREATE INDEX stocks_sector ON stocks (sector);

CREATE TABLE stock_quotes (
    symbol         text PRIMARY KEY REFERENCES stocks (symbol),
    price          numeric(14, 2) NOT NULL CHECK (price > 0),
    previous_close numeric(14, 2) NOT NULL CHECK (previous_close > 0),
    open           numeric(14, 2) NOT NULL,
    high           numeric(14, 2) NOT NULL,
    low            numeric(14, 2) NOT NULL CHECK (low > 0),
    volume         bigint NOT NULL CHECK (volume >= 0),
    buy_liquidity  bigint NOT NULL CHECK (buy_liquidity >= 0),
    sell_liquidity bigint NOT NULL CHECK (sell_liquidity >= 0),
    step           bigint NOT NULL CHECK (step >= 0),
    CONSTRAINT stock_quotes_range CHECK (low <= LEAST(open, price) AND high >= GREATEST(open, price))
);

CREATE TABLE candles (
    symbol     text NOT NULL REFERENCES stocks (symbol),
    timeframe  text NOT NULL CHECK (timeframe IN ('1m', '1d')),
    started_at timestamptz NOT NULL,
    open       numeric(14, 2) NOT NULL,
    high       numeric(14, 2) NOT NULL,
    low        numeric(14, 2) NOT NULL CHECK (low > 0),
    close      numeric(14, 2) NOT NULL,
    volume     bigint NOT NULL CHECK (volume >= 0),
    PRIMARY KEY (symbol, timeframe, started_at),
    CONSTRAINT candles_range CHECK (low <= LEAST(open, close) AND high >= GREATEST(open, close))
);

CREATE TABLE market_state (
    singleton     boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    seed          bigint NOT NULL,
    step          bigint NOT NULL CHECK (step >= 0),
    simulated_at  timestamptz NOT NULL,
    phase         text NOT NULL CHECK (phase IN ('PRE_MARKET', 'OPEN', 'CLOSED')),
    regime        text NOT NULL CHECK (regime IN ('BULLISH', 'BEARISH', 'SIDEWAYS')),
    engine        jsonb NOT NULL,
    index_divisor numeric(30, 10) NOT NULL CHECK (index_divisor > 0),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE market_events (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    symbol           text REFERENCES stocks (symbol),
    headline         text NOT NULL CHECK (headline <> ''),
    impact           numeric(8, 5) NOT NULL CHECK (impact <> 0),
    duration_minutes integer NOT NULL CHECK (duration_minutes > 1),
    started_at       timestamptz NOT NULL
);
CREATE INDEX market_events_recent ON market_events (started_at DESC, id DESC);
CREATE INDEX market_events_symbol ON market_events (symbol, started_at DESC);

-- +goose Down
DROP TABLE market_events;
DROP TABLE market_state;
DROP TABLE candles;
DROP TABLE stock_quotes;
DROP TABLE stocks;
