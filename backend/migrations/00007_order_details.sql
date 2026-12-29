-- +goose Up
ALTER TABLE orders
    ADD COLUMN reason_code text,
    ADD COLUMN expires_at timestamptz,
    ADD CONSTRAINT orders_rejection_has_code CHECK (status <> 'REJECTED' OR reason_code IS NOT NULL),
    ADD CONSTRAINT orders_day_orders_expire CHECK ((time_in_force = 'DAY') = (expires_at IS NOT NULL));
CREATE INDEX orders_expiring ON orders (expires_at)
    WHERE expires_at IS NOT NULL AND status IN ('OPEN', 'PARTIALLY_FILLED');

-- +goose Down
DROP INDEX orders_expiring;
ALTER TABLE orders
    DROP CONSTRAINT orders_day_orders_expire,
    DROP CONSTRAINT orders_rejection_has_code,
    DROP COLUMN expires_at,
    DROP COLUMN reason_code;
