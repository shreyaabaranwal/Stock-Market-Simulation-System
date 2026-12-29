-- +goose Up
CREATE TABLE orders (
    id               uuid PRIMARY KEY DEFAULT uuidv7(),
    user_id          uuid NOT NULL REFERENCES wallets (user_id),
    client_order_id  text NOT NULL CHECK (length(client_order_id) BETWEEN 1 AND 64),
    symbol           text NOT NULL REFERENCES stocks (symbol),
    side             text NOT NULL CHECK (side IN ('BUY', 'SELL')),
    type             text NOT NULL CHECK (type IN ('MARKET', 'LIMIT')),
    time_in_force    text NOT NULL CHECK (time_in_force IN ('GTC', 'DAY')),
    quantity         bigint NOT NULL CHECK (quantity > 0),
    filled_quantity  bigint NOT NULL DEFAULT 0 CHECK (filled_quantity >= 0),
    limit_price      numeric(14, 2) CHECK (limit_price > 0),
    protection_price numeric(14, 2) CHECK (protection_price > 0),
    reserved_cash    numeric(20, 2) NOT NULL DEFAULT 0 CHECK (reserved_cash >= 0),
    status           text NOT NULL CHECK (status IN ('OPEN', 'PARTIALLY_FILLED', 'FILLED', 'CANCELLED', 'EXPIRED', 'REJECTED')),
    reason           text,
    simulated_at     timestamptz NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT orders_client_id_unique UNIQUE (user_id, client_order_id),
    CONSTRAINT orders_identity_unique UNIQUE (id, user_id, symbol, side),
    CONSTRAINT orders_filled_range CHECK (filled_quantity <= quantity),
    CONSTRAINT orders_price_matches_type CHECK (
        (type = 'LIMIT') = (limit_price IS NOT NULL)
        AND (type = 'LIMIT' OR time_in_force = 'DAY')
        AND (type = 'MARKET' OR protection_price IS NULL)
    ),
    CONSTRAINT orders_status_matches_fill CHECK (
        CASE status
            WHEN 'OPEN' THEN filled_quantity = 0
            WHEN 'PARTIALLY_FILLED' THEN filled_quantity > 0 AND filled_quantity < quantity
            WHEN 'FILLED' THEN filled_quantity = quantity
            WHEN 'REJECTED' THEN filled_quantity = 0
            ELSE filled_quantity < quantity
        END
    ),
    CONSTRAINT orders_reason_when_stopped CHECK (
        status NOT IN ('CANCELLED', 'EXPIRED', 'REJECTED') OR (reason IS NOT NULL AND reason <> '')
    ),
    CONSTRAINT orders_active_is_funded CHECK (
        status NOT IN ('OPEN', 'PARTIALLY_FILLED')
        OR ((side = 'SELL' OR reserved_cash > 0) AND (type = 'LIMIT' OR protection_price IS NOT NULL))
    ),
    CONSTRAINT orders_reservation_only_when_buying CHECK (
        reserved_cash = 0 OR (side = 'BUY' AND status IN ('OPEN', 'PARTIALLY_FILLED'))
    )
);
CREATE INDEX orders_user_recent ON orders (user_id, created_at DESC, id DESC);
CREATE INDEX orders_resting ON orders (symbol, side, created_at, id) WHERE status IN ('OPEN', 'PARTIALLY_FILLED');

CREATE TABLE trades (
    id                 bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id           uuid NOT NULL,
    execution_sequence integer NOT NULL CHECK (execution_sequence > 0),
    user_id            uuid NOT NULL,
    symbol             text NOT NULL,
    side               text NOT NULL,
    quantity           bigint NOT NULL CHECK (quantity > 0),
    price              numeric(14, 2) NOT NULL CHECK (price > 0),
    gross              numeric(20, 2) NOT NULL,
    fee                numeric(20, 2) NOT NULL CHECK (fee >= 0),
    realised_pnl       numeric(20, 2) NOT NULL,
    simulated_at       timestamptz NOT NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT trades_execution_unique UNIQUE (order_id, execution_sequence),
    CONSTRAINT trades_match_order FOREIGN KEY (order_id, user_id, symbol, side)
        REFERENCES orders (id, user_id, symbol, side),
    CONSTRAINT trades_gross_exact CHECK (gross = price * quantity),
    CONSTRAINT trades_buys_realise_nothing CHECK (side = 'SELL' OR realised_pnl = 0)
);
CREATE INDEX trades_user_recent ON trades (user_id, id DESC);
CREATE INDEX trades_symbol_recent ON trades (symbol, id DESC);
CREATE TRIGGER trades_append_only BEFORE UPDATE OR DELETE ON trades
    FOR EACH ROW EXECUTE FUNCTION reject_change();
CREATE TRIGGER trades_no_truncate BEFORE TRUNCATE ON trades
    FOR EACH STATEMENT EXECUTE FUNCTION reject_change();

CREATE TABLE holdings (
    user_id           uuid NOT NULL REFERENCES wallets (user_id),
    symbol            text NOT NULL REFERENCES stocks (symbol),
    quantity          bigint NOT NULL CHECK (quantity >= 0),
    reserved_quantity bigint NOT NULL DEFAULT 0,
    cost_basis        numeric(20, 2) NOT NULL CHECK (cost_basis >= 0),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, symbol),
    CONSTRAINT holdings_reserved_range CHECK (reserved_quantity BETWEEN 0 AND quantity),
    CONSTRAINT holdings_empty_costs_nothing CHECK (quantity > 0 OR cost_basis = 0)
);

CREATE TABLE wallet_transactions (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id       uuid NOT NULL REFERENCES wallets (user_id),
    kind          text NOT NULL CHECK (kind IN ('INITIAL_CREDIT', 'BUY', 'SELL', 'FEE')),
    amount        numeric(20, 2) NOT NULL CHECK (amount <> 0),
    balance_after numeric(20, 2) NOT NULL CHECK (balance_after >= 0),
    trade_id      bigint REFERENCES trades (id),
    simulated_at  timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT wallet_transactions_sign CHECK ((amount > 0) = (kind IN ('INITIAL_CREDIT', 'SELL'))),
    CONSTRAINT wallet_transactions_trade CHECK ((kind = 'INITIAL_CREDIT') = (trade_id IS NULL)),
    CONSTRAINT wallet_transactions_once_per_trade UNIQUE (trade_id, kind)
);
CREATE INDEX wallet_transactions_user_recent ON wallet_transactions (user_id, id DESC);
CREATE UNIQUE INDEX wallet_transactions_one_credit ON wallet_transactions (user_id) WHERE kind = 'INITIAL_CREDIT';
CREATE TRIGGER wallet_transactions_append_only BEFORE UPDATE OR DELETE ON wallet_transactions
    FOR EACH ROW EXECUTE FUNCTION reject_change();
CREATE TRIGGER wallet_transactions_no_truncate BEFORE TRUNCATE ON wallet_transactions
    FOR EACH STATEMENT EXECUTE FUNCTION reject_change();

-- +goose StatementBegin
CREATE FUNCTION check_ledger_continuity() RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    capital numeric(20, 2);
    previous numeric(20, 2);
    expected numeric(20, 2);
BEGIN
    SELECT initial_capital INTO capital FROM wallets WHERE user_id = NEW.user_id FOR UPDATE;
    SELECT balance_after INTO previous
    FROM wallet_transactions
    WHERE user_id = NEW.user_id
    ORDER BY id DESC
    LIMIT 1;
    IF NEW.balance_after <> COALESCE(previous, 0) + NEW.amount THEN
        RAISE EXCEPTION 'ledger entry does not continue from the previous balance'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'wallet_transactions_continuity';
    END IF;
    IF NEW.kind = 'INITIAL_CREDIT' THEN
        expected := capital;
    ELSE
        SELECT CASE
            WHEN NEW.kind = 'FEE' THEN -fee
            WHEN NEW.kind <> side THEN NULL
            WHEN side = 'BUY' THEN -gross
            ELSE gross
        END INTO expected
        FROM trades
        WHERE id = NEW.trade_id AND user_id = NEW.user_id;
    END IF;
    IF NEW.amount IS DISTINCT FROM expected THEN
        RAISE EXCEPTION 'ledger entry does not match its source'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'wallet_transactions_match_source';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER wallet_transactions_continuity BEFORE INSERT ON wallet_transactions
    FOR EACH ROW EXECUTE FUNCTION check_ledger_continuity();

-- +goose StatementBegin
CREATE FUNCTION check_wallet_matches_ledger() RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    wallet_balance numeric(20, 2);
    ledger_balance numeric(20, 2);
BEGIN
    SELECT balance INTO wallet_balance FROM wallets WHERE user_id = NEW.user_id;
    SELECT balance_after INTO ledger_balance
    FROM wallet_transactions
    WHERE user_id = NEW.user_id
    ORDER BY id DESC
    LIMIT 1;
    IF wallet_balance IS DISTINCT FROM ledger_balance THEN
        RAISE EXCEPTION 'wallet balance does not match the ledger'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'wallets_match_ledger';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER wallets_match_ledger AFTER INSERT OR UPDATE ON wallets
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_wallet_matches_ledger();
CREATE CONSTRAINT TRIGGER wallet_transactions_match_wallet AFTER INSERT ON wallet_transactions
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_wallet_matches_ledger();

-- +goose StatementBegin
CREATE FUNCTION check_trade_is_booked() RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    booked numeric(20, 2);
BEGIN
    SELECT COALESCE(SUM(amount), 0) INTO booked FROM wallet_transactions WHERE trade_id = NEW.id;
    IF booked <> (CASE NEW.side WHEN 'BUY' THEN -NEW.gross ELSE NEW.gross END) - NEW.fee THEN
        RAISE EXCEPTION 'trade is not fully recorded in the ledger'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'trades_booked_in_ledger';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER trades_booked_in_ledger AFTER INSERT ON trades
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_trade_is_booked();

-- +goose StatementBegin
CREATE FUNCTION check_order_matches_trades() RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    target uuid;
    filled bigint;
    traded bigint;
BEGIN
    IF TG_TABLE_NAME = 'orders' THEN
        target := NEW.id;
    ELSE
        target := NEW.order_id;
    END IF;
    SELECT filled_quantity INTO filled FROM orders WHERE id = target;
    SELECT COALESCE(SUM(quantity), 0) INTO traded FROM trades WHERE order_id = target;
    IF filled IS DISTINCT FROM traded THEN
        RAISE EXCEPTION 'filled quantity does not match the trades'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'orders_match_trades';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER orders_match_trades AFTER INSERT OR UPDATE OF filled_quantity ON orders
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_order_matches_trades();
CREATE CONSTRAINT TRIGGER trades_match_filled_quantity AFTER INSERT ON trades
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_order_matches_trades();

CREATE TABLE portfolio_snapshots (
    user_id        uuid NOT NULL REFERENCES wallets (user_id),
    simulated_at   timestamptz NOT NULL,
    cash           numeric(20, 2) NOT NULL CHECK (cash >= 0),
    holdings_value numeric(20, 2) NOT NULL CHECK (holdings_value >= 0),
    realised_pnl   numeric(20, 2) NOT NULL,
    unrealised_pnl numeric(20, 2) NOT NULL,
    PRIMARY KEY (user_id, simulated_at)
);

-- +goose Down
DROP TABLE portfolio_snapshots;
DROP TRIGGER wallets_match_ledger ON wallets;
DROP TABLE wallet_transactions;
DROP FUNCTION check_wallet_matches_ledger();
DROP FUNCTION check_ledger_continuity();
DROP TABLE holdings;
DROP TABLE trades;
DROP TABLE orders;
DROP FUNCTION check_order_matches_trades();
DROP FUNCTION check_trade_is_booked();
