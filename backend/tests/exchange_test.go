package tests

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/market"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/orders"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/simulation"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/tests/testdb"
)

var (
	singleDay = market.History{Seed: 1, Today: seedDay, Days: 1}
	openTime  = time.Date(2026, 1, 12, 9, 15, 0, 0, simulation.IST)
)

type exchange struct {
	*application
	processor *orders.Processor
	at        time.Time
}

func openExchange(t *testing.T) *exchange {
	t.Helper()
	app := start(t)
	if err := market.Seed(t.Context(), app.Pool, singleDay, silent); err != nil {
		t.Fatal(err)
	}
	e := &exchange{application: app, processor: orders.NewProcessor(app.Pool, silent), at: openTime}
	e.run(t, "UPDATE stock_quotes SET volume = 1")
	e.moveClock(t, openTime)
	for _, symbol := range []string{"TCS", "SBIN", "ITC"} {
		e.quote(t, symbol, "100.00", 1_000_000)
	}
	return e
}

func (e *exchange) run(t *testing.T, statement string, arguments ...any) {
	t.Helper()
	if _, err := e.Pool.Exec(t.Context(), statement, arguments...); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

func (e *exchange) moveClock(t *testing.T, at time.Time) {
	t.Helper()
	e.at = at
	phase := simulation.PhaseAt(at)
	e.run(t, "UPDATE market_state SET simulated_at = $1, phase = $2, next_tick_at = now() + interval '1 hour'", at, string(phase))
	if phase != simulation.Open {
		e.run(t, "UPDATE stock_quotes SET buy_liquidity = 0, sell_liquidity = 0")
	}
}

func (e *exchange) quote(t *testing.T, symbol, price string, liquidity int64) {
	t.Helper()
	e.run(t, `
		UPDATE stock_quotes SET price = $2::numeric, open = $2::numeric, high = $2::numeric, low = $2::numeric,
			buy_liquidity = $3, sell_liquidity = $3
		WHERE symbol = $1`, symbol, price, liquidity)
}

func (e *exchange) process(t *testing.T) {
	t.Helper()
	if err := e.processor.AfterTick(t.Context(), e.at, simulation.PhaseAt(e.at)); err != nil {
		t.Fatal(err)
	}
}

type orderReply struct {
	ID        string           `json:"id"`
	Status    string           `json:"status"`
	Quantity  int64            `json:"quantity"`
	Filled    int64            `json:"filled_quantity"`
	Remaining int64            `json:"remaining_quantity"`
	Average   *decimal.Decimal `json:"average_price"`
	Fees      decimal.Decimal  `json:"fees"`
	Reserved  decimal.Decimal  `json:"reserved_cash"`
	Reason    *string          `json:"reason"`
	Waiting   *string          `json:"waiting_for"`
	Trades    []struct {
		Sequence int             `json:"execution_sequence"`
		Quantity int64           `json:"quantity"`
		Price    decimal.Decimal `json:"price"`
		Realised decimal.Decimal `json:"realised_pnl"`
	} `json:"trades"`
}

func marketOrder(id, side, symbol string, quantity int64) map[string]any {
	return map[string]any{"client_order_id": id, "side": side, "symbol": symbol, "type": "MARKET", "quantity": quantity}
}

func (c *client) place(order map[string]any, status int, contains string) orderReply {
	c.t.Helper()
	got := c.expect(http.MethodPost, "/api/v1/orders", order, status, contains)
	if status >= 300 {
		return orderReply{}
	}
	return data[orderReply](c.t, got)
}

func (c *client) order(id string) orderReply {
	c.t.Helper()
	return data[orderReply](c.t, c.expect(http.MethodGet, "/api/v1/orders/"+id, nil, 200, id))
}

var moneyRules = map[string]string{
	"cash is not negative and covers reservations": `
		SELECT user_id::text FROM wallets WHERE balance < 0 OR reserved < 0 OR reserved > balance`,
	"the ledger adds up to the balance": `
		SELECT w.user_id::text FROM wallets w
		WHERE balance <> (SELECT SUM(amount) FROM wallet_transactions l WHERE l.user_id = w.user_id)`,
	"reserved cash belongs to active orders": `
		SELECT w.user_id::text FROM wallets w
		WHERE reserved <> (SELECT COALESCE(SUM(reserved_cash), 0) FROM orders o WHERE o.user_id = w.user_id)`,
	"each buy reserves the cost of what is left plus fees": `
		SELECT id::text FROM (
			SELECT *, COALESCE(limit_price, protection_price) * (quantity - filled_quantity) AS cost FROM orders
			WHERE side = 'BUY' AND status IN ('OPEN', 'PARTIALLY_FILLED')
		) o WHERE reserved_cash <> cost + TRUNC(cost * 0.001, 2)`,
	"reserved shares belong to active sell orders": `
		SELECT h.user_id::text FROM holdings h
		WHERE reserved_quantity <> (
			SELECT COALESCE(SUM(quantity - filled_quantity), 0) FROM orders o
			WHERE o.user_id = h.user_id AND o.symbol = h.symbol AND side = 'SELL' AND status IN ('OPEN', 'PARTIALLY_FILLED'))
			OR reserved_quantity < 0 OR reserved_quantity > quantity`,
	"every sell order has a holding": `
		SELECT id::text FROM orders o WHERE side = 'SELL' AND status IN ('OPEN', 'PARTIALLY_FILLED')
			AND NOT EXISTS (SELECT FROM holdings h WHERE h.user_id = o.user_id AND h.symbol = o.symbol)`,
	"holdings match the trades": `
		SELECT user_id::text FROM holdings FULL JOIN (
			SELECT user_id, symbol, SUM(CASE side WHEN 'BUY' THEN quantity ELSE -quantity END) AS traded
			FROM trades GROUP BY user_id, symbol
		) t USING (user_id, symbol) WHERE COALESCE(quantity, 0) <> COALESCE(traded, 0)`,
	"order fills match the trades": `
		SELECT o.id::text FROM orders o LEFT JOIN trades t ON t.order_id = o.id GROUP BY o.id
		HAVING o.filled_quantity <> COALESCE(SUM(t.quantity), 0) OR o.filled_quantity > o.quantity
			OR COALESCE(MAX(t.execution_sequence), 0) <> COUNT(t.id)`,
	"no trade is worse than its order allows": `
		SELECT o.id::text FROM orders o JOIN trades t ON t.order_id = o.id
		WHERE CASE o.side WHEN 'BUY' THEN t.price > COALESCE(limit_price, protection_price)
			ELSE t.price < COALESCE(limit_price, protection_price) END`,
	"fees are rounded down": `
		SELECT id::text FROM trades WHERE fee <> TRUNC(gross * 0.001, 2)`,
	"the profit identity holds": `
		SELECT w.user_id::text FROM wallets w
		CROSS JOIN LATERAL (
			SELECT COALESCE(SUM(h.quantity * q.price), 0) AS worth, COALESCE(SUM(h.quantity * q.price - h.cost_basis), 0) AS unrealised
			FROM holdings h JOIN stock_quotes q USING (symbol) WHERE h.user_id = w.user_id
		) held
		CROSS JOIN LATERAL (
			SELECT COALESCE(SUM(realised_pnl), 0) AS realised FROM trades t WHERE t.user_id = w.user_id
		) sold
		WHERE balance + worth - initial_capital <> realised + unrealised`,
}

func moneyProblems(t *testing.T, db testdb.Database) []string {
	t.Helper()
	batch := &pgx.Batch{}
	names := make([]string, 0, len(moneyRules))
	for name, query := range moneyRules {
		names = append(names, name)
		batch.Queue("SELECT COALESCE((SELECT string_agg(broken, ' ') FROM (" + query + ") AS found(broken)), '')")
	}
	results := db.Pool.SendBatch(t.Context(), batch)
	defer func() { _ = results.Close() }()
	var problems []string
	for _, name := range names {
		var broken string
		if err := results.QueryRow().Scan(&broken); err != nil {
			t.Fatalf("check that %s: %v", name, err)
		}
		if broken != "" {
			problems = append(problems, name+": "+broken)
		}
	}
	return problems
}

func (e *exchange) checkMoney(t *testing.T) {
	t.Helper()
	if problems := moneyProblems(t, e.Database); len(problems) > 0 {
		t.Fatalf("broken money rules: %v", problems)
	}
}

func (e *exchange) wallet(t *testing.T, user session) (balance, reserved string) {
	t.Helper()
	if err := e.Pool.QueryRow(t.Context(), "SELECT balance::text, reserved::text FROM wallets WHERE user_id = $1", user.User.ID).
		Scan(&balance, &reserved); err != nil {
		t.Fatal(err)
	}
	return balance, reserved
}

func number(i int) string {
	return strconv.Itoa(i)
}
