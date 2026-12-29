package tests

import (
	"maps"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestMarketBuyAndSellHandWorked(t *testing.T) {
	t.Parallel()
	e := openExchange(t)
	c, user := e.register(t)

	bought := c.place(marketOrder("b1", "BUY", "TCS", 100), 201, `"status":"FILLED"`)
	if !bought.Average.Equal(decimal.RequireFromString("100.05")) || !bought.Fees.Equal(decimal.RequireFromString("10.00")) {
		t.Fatalf("bought = %+v", bought)
	}
	if balance, reserved := e.wallet(t, user); balance != "989985.00" || reserved != "0.00" {
		t.Fatalf("balance %s, reserved %s", balance, reserved)
	}
	e.checkMoney(t)

	e.quote(t, "TCS", "110.00", 1_000_000)
	sold := c.place(marketOrder("s1", "SELL", "TCS", 40), 201, `"status":"FILLED"`)
	if len(sold.Trades) != 1 || !sold.Trades[0].Price.Equal(decimal.RequireFromString("109.95")) ||
		!sold.Trades[0].Realised.Equal(decimal.RequireFromString("387.61")) {
		t.Fatalf("sold = %+v", sold)
	}
	if balance, _ := e.wallet(t, user); balance != "994378.61" {
		t.Fatalf("balance = %s", balance)
	}
	if basis := text(t, e.Database, "SELECT cost_basis::text FROM holdings"); basis != "6009.00" {
		t.Fatalf("cost basis = %s", basis)
	}
	e.checkMoney(t)
	c.expect(http.MethodGet, "/api/v1/trades?symbol=tcs&limit=1", nil, 200, `"total":2`)
	c.expect(http.MethodGet, "/api/v1/orders?status=completed", nil, 200, `"total":2`)
	c.expect(http.MethodGet, "/api/v1/orders?status=open", nil, 200, `"data":[]`)
}

func TestRepeatedOrderIsPlacedOnce(t *testing.T) {
	t.Parallel()
	e := openExchange(t)
	c, user := e.register(t)
	order := marketOrder("same", "BUY", "TCS", 10)
	var mutex sync.Mutex
	statuses, ids := map[int]int{}, map[string]bool{}
	var group sync.WaitGroup
	for range 12 {
		group.Go(func() {
			got := c.send(http.MethodPost, "/api/v1/orders", order)
			mutex.Lock()
			defer mutex.Unlock()
			statuses[got.status]++
			ids[data[orderReply](t, got).ID] = true
		})
	}
	group.Wait()
	if statuses[201] != 1 || statuses[200] != 11 || len(ids) != 1 {
		t.Fatalf("statuses %v, ids %v", statuses, ids)
	}
	if trades := count(t, e.Database, "SELECT count(*) FROM trades"); trades != 1 {
		t.Fatalf("%d trades", trades)
	}
	for name, value := range map[string]any{"quantity": 11, "symbol": "SBIN", "side": "SELL"} {
		changed := maps.Clone(order)
		changed[name] = value
		c.place(changed, 409, "CLIENT_ORDER_ID_REUSED")
	}
	other, _ := e.register(t)
	other.place(order, 201, "FILLED")
	if balance, _ := e.wallet(t, user); balance != "998998.50" {
		t.Fatalf("balance = %s", balance)
	}
	e.checkMoney(t)
}

func TestFiftyOrdersAtOnceNeverOverspend(t *testing.T) {
	t.Parallel()
	e := openExchange(t)
	c, user := e.register(t)
	e.quote(t, "TCS", "1000.00", 1_000_000)
	const orders, quantity = 50, 90
	var mutex sync.Mutex
	statuses := map[int]int{}
	var group sync.WaitGroup
	for i := range orders {
		group.Go(func() {
			got := c.send(http.MethodPost, "/api/v1/orders", marketOrder("o"+number(i), "BUY", "TCS", quantity))
			if got.status == 422 && !strings.Contains(got.body, "INSUFFICIENT_FUNDS") {
				t.Errorf("rejected with %s", got.body)
			}
			mutex.Lock()
			statuses[got.status]++
			mutex.Unlock()
		})
	}
	group.Wait()
	if statuses[201] != 11 || statuses[422] != 39 {
		t.Fatalf("statuses = %v", statuses)
	}
	if balance, reserved := e.wallet(t, user); reserved != "0.00" || strings.HasPrefix(balance, "-") {
		t.Fatalf("balance %s, reserved %s", balance, reserved)
	}
	e.checkMoney(t)

	statuses = map[int]int{}
	for i := range orders {
		group.Go(func() {
			got := c.send(http.MethodPost, "/api/v1/orders", marketOrder("s"+number(i), "SELL", "TCS", quantity))
			mutex.Lock()
			statuses[got.status]++
			mutex.Unlock()
		})
	}
	group.Wait()
	if statuses[201] != 11 || statuses[422] != 39 {
		t.Fatalf("sell statuses = %v", statuses)
	}
	if held := count(t, e.Database, "SELECT sum(quantity) FROM holdings"); held != 0 {
		t.Fatalf("%d shares left", held)
	}
	e.checkMoney(t)
}

func TestRejectedOrdersMoveNoMoney(t *testing.T) {
	t.Parallel()
	e := openExchange(t)
	c, user := e.register(t)
	c.place(marketOrder("funds", "BUY", "TCS", 1_000_000), 422, "INSUFFICIENT_FUNDS")
	c.place(marketOrder("shares", "SELL", "TCS", 1), 422, "INSUFFICIENT_SHARES")
	e.run(t, "UPDATE market_state SET next_tick_at = now() - interval '1 minute'")
	c.place(marketOrder("stale", "BUY", "TCS", 1), 422, "PRICE_STALE")
	e.moveClock(t, openTime.Add(-10*time.Minute))
	c.place(marketOrder("early", "BUY", "TCS", 1), 422, "MARKET_CLOSED")
	e.moveClock(t, openTime)
	c.place(marketOrder("early", "BUY", "TCS", 1), 422, "MARKET_CLOSED")

	rejected := data[[]orderReply](t, c.expect(http.MethodGet, "/api/v1/orders?status=rejected", nil, 200, `"total":4`))
	for _, order := range rejected {
		if order.Reason == nil || *order.Reason == "" || order.Filled != 0 {
			t.Errorf("order = %+v", order)
		}
	}
	if balance, reserved := e.wallet(t, user); balance != "1000000.00" || reserved != "0.00" {
		t.Fatalf("balance %s, reserved %s", balance, reserved)
	}
	if moved := count(t, e.Database, "SELECT (SELECT count(*) FROM trades) + (SELECT count(*) FROM holdings) + count(*) FROM wallet_transactions"); moved != 1 {
		t.Fatalf("%d unexpected rows", moved-1)
	}
}

func TestInvalidOrdersAreNotStored(t *testing.T) {
	t.Parallel()
	e := openExchange(t)
	c, _ := e.register(t)
	for field, value := range map[string]any{
		"client_order_id": "has spaces", "symbol": "NOPE", "side": "HOLD", "type": "STOP", "quantity": 0,
		"limit_price": "5", "time_in_force": "GTC",
	} {
		order := marketOrder("x", "BUY", "TCS", 1)
		order[field] = value
		c.place(order, 422, `"`+field+`":`)
	}
	order := marketOrder("x", "BUY", "TCS", 1)
	order["price"] = "1.00"
	c.place(order, 400, `"price":"This field is not recognised."`)
	delete(order, "price")
	order["quantity"] = 1.5
	c.place(order, 400, `"quantity":`)
	if stored := count(t, e.Database, "SELECT count(*) FROM orders"); stored != 0 {
		t.Fatalf("%d orders stored", stored)
	}
}

func TestLargeMarketOrderFillsInPartsAndExpiresAtTheClose(t *testing.T) {
	t.Parallel()
	e := openExchange(t)
	c, user := e.register(t)
	e.quote(t, "TCS", "100.00", 300)
	placed := c.place(marketOrder("big", "BUY", "TCS", 1000), 201, `"status":"PARTIALLY_FILLED"`)
	if placed.Filled != 300 || placed.Waiting == nil || !strings.Contains(*placed.Waiting, "700 of 1000 shares are left") {
		t.Fatalf("placed = %+v", placed)
	}
	e.process(t)
	if got := c.order(placed.ID); got.Filled != 300 {
		t.Fatalf("filled %d without new liquidity", got.Filled)
	}
	e.quote(t, "TCS", "101.00", 500)
	e.process(t)
	e.quote(t, "TCS", "120.00", 500)
	e.process(t)
	got := c.order(placed.ID)
	if got.Filled != 800 || len(got.Trades) != 2 || got.Trades[1].Sequence != 2 {
		t.Fatalf("order = %+v", got)
	}
	e.checkMoney(t)

	e.moveClock(t, openTime.Add(6*time.Hour+15*time.Minute))
	e.process(t)
	got = c.order(placed.ID)
	if got.Status != "EXPIRED" || got.Filled != 800 || got.Reason == nil || !got.Reserved.IsZero() {
		t.Fatalf("order = %+v", got)
	}
	if _, reserved := e.wallet(t, user); reserved != "0.00" {
		t.Fatalf("reserved = %s", reserved)
	}
	e.checkMoney(t)
}

func TestEstimateMatchesTheTrade(t *testing.T) {
	t.Parallel()
	e := openExchange(t)
	c, _ := e.register(t)
	type estimate struct {
		Price    decimal.Decimal `json:"price"`
		Fee      decimal.Decimal `json:"fee"`
		Total    decimal.Decimal `json:"total"`
		Reserved decimal.Decimal `json:"reserved"`
		Problem  *string         `json:"problem"`
	}
	order := marketOrder("", "BUY", "SBIN", 50_000)
	delete(order, "client_order_id")
	if got := data[estimate](t, c.expect(http.MethodPost, "/api/v1/orders/estimate", order, 200, "INSUFFICIENT_FUNDS")); got.Problem == nil {
		t.Fatal("no problem reported")
	}
	order["quantity"] = 5000
	expected := data[estimate](t, c.expect(http.MethodPost, "/api/v1/orders/estimate", order, 200, `"problem":null`))
	order["client_order_id"] = "real"
	placed := c.place(order, 201, "FILLED")
	paid := placed.Average.Mul(decimal.NewFromInt(5000)).Add(placed.Fees)
	if !placed.Average.Equal(expected.Price) || !placed.Fees.Equal(expected.Fee) || !paid.Equal(expected.Total) ||
		expected.Reserved.LessThan(expected.Total) {
		t.Fatalf("estimate %+v, order %+v", expected, placed)
	}
	if orders := count(t, e.Database, "SELECT count(*) FROM orders"); orders != 1 {
		t.Fatalf("%d orders exist", orders)
	}
}

func TestOrdersArePrivate(t *testing.T) {
	t.Parallel()
	e := openExchange(t)
	owner, _ := e.register(t)
	other, _ := e.register(t)
	placed := owner.place(marketOrder("mine", "BUY", "TCS", 1), 201, "")
	other.expect(http.MethodGet, "/api/v1/orders/"+placed.ID, nil, 404, "ORDER_NOT_FOUND")
	other.expect(http.MethodGet, "/api/v1/orders/nonsense", nil, 404, "ORDER_NOT_FOUND")
	other.expect(http.MethodGet, "/api/v1/orders", nil, 200, `"total":0`)
	other.expect(http.MethodGet, "/api/v1/trades", nil, 200, `"total":0`)
}
