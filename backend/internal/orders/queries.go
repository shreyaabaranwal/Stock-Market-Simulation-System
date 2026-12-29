package orders

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/apperr"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/httpx"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/matching"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/simulation"
)

type View struct {
	Order
	AveragePrice *decimal.Decimal
	Fees         decimal.Decimal
	MarketPrice  decimal.Decimal
	Phase        simulation.Phase
}

type Trade struct {
	ID          int64
	OrderID     uuid.UUID
	Sequence    int
	Symbol      string
	Side        matching.Side
	Quantity    int64
	Price       decimal.Decimal
	Gross       decimal.Decimal
	Fee         decimal.Decimal
	Realised    decimal.Decimal
	SimulatedAt time.Time
}

const viewQuery = "SELECT " + orderColumns + `, executed.average, executed.fees, q.price, m.phase
	FROM orders o JOIN stock_quotes q USING (symbol) CROSS JOIN market_state m
	CROSS JOIN LATERAL (
		SELECT ROUND(SUM(gross) / SUM(quantity), 2) AS average, COALESCE(SUM(fee), 0) AS fees FROM trades WHERE order_id = o.id
	) executed `

func scanView(row pgx.CollectableRow) (View, error) {
	var v View
	err := row.Scan(append(v.fields(), &v.AveragePrice, &v.Fees, &v.MarketPrice, &v.Phase)...)
	return v, err
}

func (s *Service) Find(ctx context.Context, userID, orderID uuid.UUID) (View, []Trade, error) {
	rows, err := s.pool.Query(ctx, viewQuery+"WHERE o.id = $1 AND o.user_id = $2", orderID, userID)
	if err != nil {
		return View{}, nil, fmt.Errorf("read order: %w", err)
	}
	view, err := pgx.CollectExactlyOneRow(rows, scanView)
	if errors.Is(err, pgx.ErrNoRows) {
		return View{}, nil, apperr.OrderNotFound()
	}
	if err != nil {
		return View{}, nil, fmt.Errorf("read order: %w", err)
	}
	trades, err := s.trades(ctx, "WHERE order_id = $1 ORDER BY id", orderID)
	return view, trades, err
}

var statusGroups = map[string][]string{
	"all":       {string(Open), string(PartiallyFilled), string(Filled), string(Cancelled), string(Expired), string(Rejected)},
	"open":      {string(Open), string(PartiallyFilled)},
	"completed": {string(Filled)},
	"stopped":   {string(Cancelled), string(Expired)},
	"rejected":  {string(Rejected)},
}

func (s *Service) List(ctx context.Context, userID uuid.UUID, group, symbol string, page httpx.Page) ([]View, int, error) {
	const filter = "WHERE o.user_id = $1 AND o.status = ANY($2) AND ($3 = '' OR o.symbol = $3)"
	var total int
	err := s.pool.QueryRow(ctx, "SELECT COUNT(*) FROM orders o "+filter, userID, statusGroups[group], symbol).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("count orders: %w", err)
	}
	rows, err := s.pool.Query(ctx, viewQuery+filter+" ORDER BY o.created_at DESC, o.id DESC LIMIT $4 OFFSET $5",
		userID, statusGroups[group], symbol, page.Limit, page.Offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list orders: %w", err)
	}
	views, err := pgx.CollectRows(rows, scanView)
	return views, total, err
}

func (s *Service) Trades(ctx context.Context, userID uuid.UUID, symbol string, page httpx.Page) ([]Trade, int, error) {
	const filter = "WHERE user_id = $1 AND ($2 = '' OR symbol = $2)"
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT COUNT(*) FROM trades "+filter, userID, symbol).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count trades: %w", err)
	}
	trades, err := s.trades(ctx, filter+" ORDER BY id DESC LIMIT $3 OFFSET $4", userID, symbol, page.Limit, page.Offset)
	return trades, total, err
}

func (s *Service) trades(ctx context.Context, filter string, arguments ...any) ([]Trade, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, order_id, execution_sequence, symbol, side, quantity, price, gross, fee, realised_pnl, simulated_at
		FROM trades `+filter, arguments...)
	if err != nil {
		return nil, fmt.Errorf("read trades: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Trade])
}

func (v *View) WaitingFor() string {
	if !v.Active() {
		return ""
	}
	if v.Phase != simulation.Open {
		return "Waiting for the market to open."
	}
	if v.Type == Limit {
		limit, price := v.LimitPrice.StringFixed(2), v.MarketPrice.StringFixed(2)
		if v.Side == matching.Buy && v.MarketPrice.GreaterThan(*v.LimitPrice) {
			return fmt.Sprintf("Waiting for a seller at ₹%s or less. The price is ₹%s.", limit, price)
		}
		if v.Side == matching.Sell && v.MarketPrice.LessThan(*v.LimitPrice) {
			return fmt.Sprintf("Waiting for a buyer at ₹%s or more. The price is ₹%s.", limit, price)
		}
	}
	counterparty := "buyers"
	if v.Side == matching.Buy {
		counterparty = "sellers"
	}
	return fmt.Sprintf("Waiting for more %s. %d of %d shares are left.", counterparty, v.Remaining(), v.Quantity)
}
