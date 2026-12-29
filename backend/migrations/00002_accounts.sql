-- +goose Up
CREATE TABLE users (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    email         text NOT NULL CHECK (email = lower(btrim(email)) AND length(email) BETWEEN 3 AND 254),
    display_name  text NOT NULL CHECK (length(btrim(display_name)) BETWEEN 1 AND 60),
    password_hash text NOT NULL CHECK (password_hash LIKE '$argon2id$%'),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_email_unique UNIQUE (email)
);

CREATE TABLE refresh_tokens (
    id         uuid PRIMARY KEY DEFAULT uuidv7(),
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    family_id  uuid NOT NULL,
    token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL CHECK (expires_at > created_at),
    used_at    timestamptz,
    revoked_at timestamptz
);
CREATE INDEX refresh_tokens_family ON refresh_tokens (family_id);
CREATE INDEX refresh_tokens_user ON refresh_tokens (user_id);
CREATE INDEX refresh_tokens_expiry ON refresh_tokens (expires_at);

CREATE TABLE wallets (
    user_id         uuid PRIMARY KEY REFERENCES users (id) ON DELETE RESTRICT,
    initial_capital numeric(20, 2) NOT NULL CHECK (initial_capital > 0),
    balance         numeric(20, 2) NOT NULL CHECK (balance >= 0),
    reserved        numeric(20, 2) NOT NULL DEFAULT 0,
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT wallets_reserved_range CHECK (reserved BETWEEN 0 AND balance)
);
CREATE TRIGGER wallets_initial_capital_fixed BEFORE UPDATE ON wallets
    FOR EACH ROW WHEN (NEW.initial_capital <> OLD.initial_capital OR NEW.user_id <> OLD.user_id)
    EXECUTE FUNCTION reject_change();

-- +goose Down
DROP TABLE wallets;
DROP TABLE refresh_tokens;
DROP TABLE users;
