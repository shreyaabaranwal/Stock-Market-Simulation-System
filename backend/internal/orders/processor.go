package orders

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/matching"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/portfolio"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/simulation"
)

type Processor struct {
	pool   *pgxpool.Pool
	logger *slog.Logger
}

func NewProcessor(pool *pgxpool.Pool, logger *slog.Logger) *Processor {
	return &Processor{pool: pool, logger: logger}
}

type candidate struct {
	ID     uuid.UUID
	UserID uuid.UUID
	Symbol string
	Side   matching.Side
}

type liquidityKey struct {
	symbol string
	side   matching.Side
}

func (p *Processor) AfterTick(ctx context.Context, at time.Time, phase simulation.Phase) error {
	if err := p.expire(ctx, at); err != nil {
		return err
	}
	if phase != simulation.Open {
		return nil
	}
	return p.match(ctx, at)
}

func (p *Processor) expire(ctx context.Context, at time.Time) error {
	due, err := p.candidates(ctx, `
		SELECT id, user_id, symbol, side FROM orders
		WHERE status IN ('OPEN', 'PARTIALLY_FILLED') AND expires_at <= $1
		ORDER BY expires_at, id`, at)
	if err != nil {
		return err
	}
	for _, order := range due {
		if err := p.expireOne(ctx, order); err != nil {
			p.report(ctx, "expire order", order, err)
		}
	}
	return ctx.Err()
}

func (p *Processor) expireOne(ctx context.Context, due candidate) error {
	return p.withLockedOrder(ctx, due, func(tx pgx.Tx, wallet portfolio.Wallet, order *Order) error {
		return release(ctx, tx, wallet, order, Expired, "MARKET_CLOSED", "The market closed before the order was filled.")
	})
}

func (p *Processor) match(ctx context.Context, at time.Time) error {
	marketable, err := p.candidates(ctx, `
		SELECT o.id, o.user_id, o.symbol, o.side
		FROM orders o JOIN stock_quotes q USING (symbol)
		WHERE o.status IN ('OPEN', 'PARTIALLY_FILLED')
			AND (o.type = 'MARKET' OR (o.side = 'BUY' AND o.limit_price >= q.price) OR (o.side = 'SELL' AND o.limit_price <= q.price))
		ORDER BY o.symbol, o.side, o.type = 'MARKET' DESC,
			CASE WHEN o.side = 'BUY' THEN -o.limit_price ELSE o.limit_price END, o.created_at, o.id`)
	if err != nil {
		return err
	}
	exhausted := map[liquidityKey]bool{}
	for _, order := range marketable {
		key := liquidityKey{order.Symbol, order.Side}
		if exhausted[key] {
			continue
		}
		left, err := p.matchOne(ctx, order, at)
		if err != nil {
			p.report(ctx, "match order", order, err)
			continue
		}
		exhausted[key] = left == 0
	}
	return ctx.Err()
}

func (p *Processor) matchOne(ctx context.Context, next candidate, at time.Time) (int64, error) {
	left := int64(1)
	err := p.withLockedOrder(ctx, next, func(tx pgx.Tx, wallet portfolio.Wallet, order *Order) error {
		holding, err := portfolio.LockHolding(ctx, tx, order.UserID, order.Symbol)
		if err != nil {
			return err
		}
		quote, err := lockQuote(ctx, tx, order.Symbol)
		if err != nil {
			return err
		}
		filled, err := fill(ctx, tx, wallet, holding, order, quote, at)
		left = quote.Liquidity(order.Side) - filled
		return err
	})
	return left, err
}

func (p *Processor) withLockedOrder(
	ctx context.Context, target candidate, act func(tx pgx.Tx, wallet portfolio.Wallet, order *Order) error,
) error {
	return pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		wallet, err := portfolio.LockWallet(ctx, tx, target.UserID)
		if err != nil {
			return err
		}
		order, err := lockOrder(ctx, tx, target.UserID, target.ID)
		if err != nil || !order.Active() {
			return err
		}
		return act(tx, wallet, &order)
	})
}

func (p *Processor) candidates(ctx context.Context, query string, arguments ...any) ([]candidate, error) {
	rows, err := p.pool.Query(ctx, query, arguments...)
	if err != nil {
		return nil, fmt.Errorf("find orders: %w", err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[candidate])
	if err != nil {
		return nil, fmt.Errorf("read orders: %w", err)
	}
	return found, nil
}

func (p *Processor) report(ctx context.Context, action string, order candidate, err error) {
	p.logger.ErrorContext(ctx, "order processing failed", "action", action, "order_id", order.ID, "error", err)
}
