package orders

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/apperr"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/database"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/matching"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/portfolio"
)

const orderColumns = `o.id, o.user_id, o.client_order_id, o.symbol, o.side, o.type, o.time_in_force, o.quantity,
	o.filled_quantity, o.limit_price, o.protection_price, o.reserved_cash, o.status, o.reason, o.reason_code,
	o.expires_at, o.simulated_at, o.created_at, o.updated_at`

func (o *Order) fields() []any {
	return []any{
		&o.ID, &o.UserID, &o.ClientOrderID, &o.Symbol, &o.Side, &o.Type, &o.TimeInForce, &o.Quantity,
		&o.FilledQuantity, &o.LimitPrice, &o.ProtectionPrice, &o.ReservedCash, &o.Status, &o.Reason, &o.ReasonCode,
		&o.ExpiresAt, &o.SimulatedAt, &o.CreatedAt, &o.UpdatedAt,
	}
}

func findByClientID(ctx context.Context, tx pgx.Tx, userID uuid.UUID, clientID string) (Order, bool, error) {
	var order Order
	err := tx.QueryRow(ctx, "SELECT "+orderColumns+" FROM orders o WHERE o.user_id = $1 AND o.client_order_id = $2",
		userID, clientID).Scan(order.fields()...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, false, nil
	}
	if err != nil {
		return Order{}, false, fmt.Errorf("find order by client id: %w", err)
	}
	return order, true, nil
}

func lockOrder(ctx context.Context, tx pgx.Tx, userID, orderID uuid.UUID) (Order, error) {
	var order Order
	err := tx.QueryRow(ctx, "SELECT "+orderColumns+" FROM orders o WHERE o.id = $1 AND o.user_id = $2 FOR UPDATE",
		orderID, userID).Scan(order.fields()...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, apperr.OrderNotFound()
	}
	if err != nil {
		return Order{}, fmt.Errorf("lock order: %w", err)
	}
	return order, nil
}

func insertOrder(ctx context.Context, tx pgx.Tx, order *Order) error {
	err := tx.QueryRow(ctx, `
		INSERT INTO orders (user_id, client_order_id, symbol, side, type, time_in_force, quantity, limit_price,
			protection_price, reserved_cash, status, reason, reason_code, expires_at, simulated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		RETURNING id, created_at, updated_at`,
		order.UserID, order.ClientOrderID, order.Symbol, string(order.Side), string(order.Type), string(order.TimeInForce),
		order.Quantity, order.LimitPrice, order.ProtectionPrice, order.ReservedCash, string(order.Status), order.Reason,
		order.ReasonCode, order.ExpiresAt, order.SimulatedAt).
		Scan(&order.ID, &order.CreatedAt, &order.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store order: %w", err)
	}
	return nil
}

func saveOrder(ctx context.Context, tx pgx.Tx, order *Order) error {
	err := tx.QueryRow(ctx, `
		UPDATE orders SET filled_quantity = $2, reserved_cash = $3, status = $4, reason = $5, reason_code = $6,
			updated_at = now() WHERE id = $1 RETURNING updated_at`,
		order.ID, order.FilledQuantity, order.ReservedCash, string(order.Status), order.Reason, order.ReasonCode).
		Scan(&order.UpdatedAt)
	if err != nil {
		return fmt.Errorf("save order: %w", err)
	}
	return nil
}

func insertTrade(
	ctx context.Context, tx pgx.Tx, order *Order, fill matching.Fill, execution portfolio.Execution, at time.Time,
) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `
		INSERT INTO trades (order_id, execution_sequence, user_id, symbol, side, quantity, price, gross, fee, realised_pnl, simulated_at)
		SELECT $1, COALESCE(MAX(execution_sequence), 0) + 1, $2, $3, $4, $5, $6, $7, $8, $9, $10
		FROM trades WHERE order_id = $1
		RETURNING id`,
		order.ID, order.UserID, order.Symbol, string(order.Side), fill.Quantity, fill.Price,
		execution.Gross, execution.Fee, execution.Realised, at).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store trade: %w", err)
	}
	return id, nil
}

const quoteQuery = `
	SELECT q.price, s.tick_size, s.average_daily_volume, q.buy_liquidity, q.sell_liquidity
	FROM stock_quotes q JOIN stocks s USING (symbol) WHERE q.symbol = $1`

func readQuote(ctx context.Context, db database.Querier, symbol, lock string) (matching.Quote, error) {
	var quote matching.Quote
	err := db.QueryRow(ctx, quoteQuery+lock, symbol).
		Scan(&quote.Price, &quote.TickSize, &quote.AverageVolume, &quote.BuyLiquidity, &quote.SellLiquidity)
	if errors.Is(err, pgx.ErrNoRows) {
		return matching.Quote{}, apperr.Validation(map[string]string{"symbol": "Choose a listed stock."})
	}
	if err != nil {
		return matching.Quote{}, fmt.Errorf("read quote: %w", err)
	}
	return quote, nil
}

func lockQuote(ctx context.Context, tx pgx.Tx, symbol string) (matching.Quote, error) {
	return readQuote(ctx, tx, symbol, " FOR UPDATE OF q")
}

func takeLiquidity(ctx context.Context, tx pgx.Tx, order *Order, quantity int64) error {
	column := "sell_liquidity"
	if order.Side == matching.Buy {
		column = "buy_liquidity"
	}
	_, err := tx.Exec(ctx, "UPDATE stock_quotes SET "+column+" = "+column+" - $2 WHERE symbol = $1", order.Symbol, quantity)
	if err != nil {
		return fmt.Errorf("take liquidity: %w", err)
	}
	return nil
}
