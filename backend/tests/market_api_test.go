package tests

import (
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/market"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/simulation"
)

type quote struct {
	Symbol        string          `json:"symbol"`
	Name          string          `json:"name"`
	Sector        string          `json:"sector"`
	Price         decimal.Decimal `json:"price"`
	PreviousClose decimal.Decimal `json:"previous_close"`
	Change        decimal.Decimal `json:"change"`
	ChangePercent decimal.Decimal `json:"change_percent"`
	Volume        int64           `json:"volume"`
	MarketCap     decimal.Decimal `json:"market_cap"`
}

type candle struct {
	Time   time.Time       `json:"time"`
	Open   decimal.Decimal `json:"open"`
	High   decimal.Decimal `json:"high"`
	Low    decimal.Decimal `json:"low"`
	Close  decimal.Decimal `json:"close"`
	Volume int64           `json:"volume"`
}

func tradingApplication(t *testing.T, ticksAfterOpen int) (*application, *market.Engine) {
	t.Helper()
	app := start(t)
	if err := market.Seed(t.Context(), app.Pool, shortHistory, silent); err != nil {
		t.Fatal(err)
	}
	engine := engineFor(t, app.Database)
	advance(t, engine, ticksToOpen+ticksAfterOpen)
	return app, engine
}

func TestEveryTimeframeAgreesWithTheStoredCandles(t *testing.T) {
	t.Parallel()
	app, _ := tradingApplication(t, 330)
	c, _ := app.register(t)
	for _, symbol := range []string{"TCS", "TATAMOTORS"} {
		minutes := storedCandles(t, app.Database, symbol, simulation.Minute)
		days := storedCandles(t, app.Database, symbol, simulation.Day)
		for timeframe, bucket := range map[string]func(time.Time) time.Time{
			"1m":  func(at time.Time) time.Time { return at },
			"5m":  func(at time.Time) time.Time { return intraday(at, 5) },
			"15m": func(at time.Time) time.Time { return intraday(at, 15) },
			"1h":  func(at time.Time) time.Time { return intraday(at, 60) },
			"1d":  func(at time.Time) time.Time { return at },
			"1w": func(at time.Time) time.Time {
				return at.AddDate(0, 0, -int(at.In(simulation.IST).Weekday()-time.Monday))
			},
			"1M": func(at time.Time) time.Time { return at.AddDate(0, 0, 1-at.In(simulation.IST).Day()) },
		} {
			source := minutes
			if timeframe == "1d" || timeframe == "1w" || timeframe == "1M" {
				source = days
			}
			expected := groupedByHand(source, bucket)
			for _, limit := range []int{1, 7, 1000} {
				got := data[[]candle](t, c.expect(http.MethodGet,
					"/api/v1/stocks/"+symbol+"/history?timeframe="+timeframe+"&limit="+strconv.Itoa(limit), nil, 200, `"simulated":true`))
				wanted := expected[max(0, len(expected)-limit):]
				if len(got) != len(wanted) {
					t.Fatalf("%s %s limit %d: %d candles, expected %d", symbol, timeframe, limit, len(got), len(wanted))
				}
				for i, candle := range got {
					w := wanted[i]
					if !candle.Time.Equal(w.Time) || !candle.Open.Equal(w.Open) || !candle.High.Equal(w.High) ||
						!candle.Low.Equal(w.Low) || !candle.Close.Equal(w.Close) || candle.Volume != w.Volume {
						t.Fatalf("%s %s limit %d candle %d: got %+v, expected %+v", symbol, timeframe, limit, i, candle, w)
					}
				}
			}
		}
	}
}

func intraday(at time.Time, minutes int) time.Time {
	local := at.In(simulation.IST)
	sinceOpen := local.Hour()*60 + local.Minute() - (9*60 + 15)
	return local.Add(-time.Duration(sinceOpen%minutes) * time.Minute)
}

func groupedByHand(source []simulation.Candle, bucket func(time.Time) time.Time) []candle {
	groups := map[int64][]simulation.Candle{}
	var starts []int64
	for _, item := range source {
		start := bucket(item.Start).Unix()
		if _, found := groups[start]; !found {
			starts = append(starts, start)
		}
		groups[start] = append(groups[start], item)
	}
	slices.Sort(starts)
	var result []candle
	for _, start := range starts {
		group := groups[start]
		made := candle{Time: time.Unix(start, 0), Open: group[0].Open, Close: group[len(group)-1].Close, High: group[0].High, Low: group[0].Low}
		for _, item := range group {
			if item.High.GreaterThan(made.High) {
				made.High = item.High
			}
			if item.Low.LessThan(made.Low) {
				made.Low = item.Low
			}
			made.Volume += item.Volume
		}
		result = append(result, made)
	}
	return result
}

func TestStockSearchFilterSortAndPages(t *testing.T) {
	t.Parallel()
	app, _ := tradingApplication(t, 20)
	c, _ := app.register(t)
	symbols := func(query string) []string {
		var found []string
		for _, stock := range data[[]quote](t, c.expect(http.MethodGet, "/api/v1/stocks"+query, nil, 200, `"simulated":true`)) {
			found = append(found, stock.Symbol)
		}
		return found
	}
	if got := symbols("?search=tata"); !slices.Equal(got, []string{"TATAMOTORS", "TCS"}) {
		t.Errorf("search = %v", got)
	}
	if got := symbols("?sector=Automobile&order=desc"); !slices.Equal(got, []string{"TATAMOTORS", "MARUTI"}) {
		t.Errorf("sector = %v", got)
	}
	if got := symbols("?search=%25"); len(got) != 0 {
		t.Errorf("a wildcard matched %v", got)
	}
	all := symbols("")
	if paged := append(symbols("?limit=10"), symbols("?limit=10&offset=10")...); !slices.Equal(paged, all) || len(all) != 18 {
		t.Errorf("pages = %v", paged)
	}
	c.expect(http.MethodGet, "/api/v1/stocks?limit=2", nil, 200, `"total":18,"limit":2,"offset":0,"sectors":["Automobile"`)
	for name, value := range map[string]func(quote) decimal.Decimal{
		"price":      func(q quote) decimal.Decimal { return q.Price },
		"change":     func(q quote) decimal.Decimal { return q.Price.Div(q.PreviousClose) },
		"volume":     func(q quote) decimal.Decimal { return decimal.NewFromInt(q.Volume) },
		"market_cap": func(q quote) decimal.Decimal { return q.MarketCap },
	} {
		stocks := data[[]quote](t, c.expect(http.MethodGet, "/api/v1/stocks?order=desc&sort="+name, nil, 200, ""))
		if !slices.IsSortedFunc(stocks, func(a, b quote) int { return value(b).Cmp(value(a)) }) {
			t.Errorf("not sorted by %s", name)
		}
	}
	for _, query := range []string{"?sort=password", "?order=up", "?limit=0", "?limit=101", "?offset=-1", "?limit=x"} {
		c.expect(http.MethodGet, "/api/v1/stocks"+query, nil, 422, "VALIDATION_FAILED")
	}
}

func TestMarketSummaries(t *testing.T) {
	t.Parallel()
	app, _ := tradingApplication(t, 100)
	c, _ := app.register(t)
	all := data[[]quote](t, c.expect(http.MethodGet, "/api/v1/stocks", nil, 200, ""))
	rising, falling := 0, 0
	for _, stock := range all {
		if !stock.Change.Equal(stock.Price.Sub(stock.PreviousClose)) {
			t.Errorf("%s change = %s", stock.Symbol, stock.Change)
		}
		rising += map[bool]int{true: 1}[stock.Change.IsPositive()]
		falling += map[bool]int{true: 1}[stock.Change.IsNegative()]
	}
	ratio := func(q quote) decimal.Decimal { return q.Price.Div(q.PreviousClose) }
	gainers := data[[]quote](t, c.expect(http.MethodGet, "/api/v1/market/gainers?limit=50", nil, 200, ""))
	losers := data[[]quote](t, c.expect(http.MethodGet, "/api/v1/market/losers?limit=50", nil, 200, ""))
	if len(gainers) != rising || len(losers) != falling {
		t.Errorf("%d gainers and %d losers, expected %d and %d", len(gainers), len(losers), rising, falling)
	}
	if !slices.IsSortedFunc(gainers, func(a, b quote) int { return ratio(b).Cmp(ratio(a)) }) ||
		!slices.IsSortedFunc(losers, func(a, b quote) int { return ratio(a).Cmp(ratio(b)) }) {
		t.Error("gainers or losers are out of order")
	}
	active := data[[]quote](t, c.expect(http.MethodGet, "/api/v1/market/active", nil, 200, ""))
	turnover := func(q quote) decimal.Decimal { return q.Price.Mul(decimal.NewFromInt(q.Volume)) }
	if len(active) != 5 || !slices.IsSortedFunc(active, func(a, b quote) int { return turnover(b).Cmp(turnover(a)) }) {
		t.Errorf("active = %+v", active)
	}

	type overview struct {
		Status struct {
			Phase string `json:"phase"`
			Live  bool   `json:"live"`
		} `json:"status"`
		Indices []struct {
			Name  string          `json:"name"`
			Value decimal.Decimal `json:"value"`
		} `json:"indices"`
		Breadth struct {
			Advancing int `json:"advancing"`
			Declining int `json:"declining"`
		} `json:"breadth"`
	}
	got := data[overview](t, c.expect(http.MethodGet, "/api/v1/market/overview", nil, 200, `"simulated":true`))
	if got.Status.Phase != "OPEN" || !got.Status.Live || got.Breadth.Advancing != rising || got.Breadth.Declining != falling {
		t.Errorf("overview = %+v", got)
	}
	worth := decimal.Zero
	for _, stock := range all {
		worth = worth.Add(stock.MarketCap)
	}
	divisor := decimal.RequireFromString(text(t, app.Database, "SELECT index_divisor::text FROM market_state"))
	if len(got.Indices) != 4 || got.Indices[0].Name != market.MarketIndex || !got.Indices[0].Value.Equal(worth.DivRound(divisor, 2)) {
		t.Errorf("indices = %+v", got.Indices)
	}
	if _, err := app.Pool.Exec(t.Context(), "UPDATE market_state SET next_tick_at = now() - interval '11 seconds'"); err != nil {
		t.Fatal(err)
	}
	c.expect(http.MethodGet, "/api/v1/market/overview", nil, 200, `"live":false`)
}

func TestStockDetailsBookAndTape(t *testing.T) {
	t.Parallel()
	app, engine := tradingApplication(t, 40)
	c, _ := app.register(t)
	type detail struct {
		quote
		Fundamentals struct {
			PriceToEarnings  decimal.Decimal `json:"price_to_earnings"`
			EarningsPerShare decimal.Decimal `json:"earnings_per_share"`
			YearHigh         decimal.Decimal `json:"year_high"`
			YearLow          decimal.Decimal `json:"year_low"`
		} `json:"fundamentals"`
		Related []quote `json:"related"`
	}
	tcs := data[detail](t, c.expect(http.MethodGet, "/api/v1/stocks/tcs", nil, 200, `"symbol":"TCS"`))
	if !tcs.Fundamentals.PriceToEarnings.Equal(tcs.Price.DivRound(tcs.Fundamentals.EarningsPerShare, 2)) {
		t.Errorf("price to earnings = %s", tcs.Fundamentals.PriceToEarnings)
	}
	if tcs.Fundamentals.YearHigh.LessThan(tcs.Price) || tcs.Fundamentals.YearLow.GreaterThan(tcs.Price) {
		t.Errorf("year range = %+v", tcs.Fundamentals)
	}
	if len(tcs.Related) != 2 || tcs.Related[0].Sector != tcs.Sector || tcs.Related[0].Symbol == "TCS" {
		t.Errorf("related = %+v", tcs.Related)
	}

	type level struct {
		Price    decimal.Decimal `json:"price"`
		Quantity int64           `json:"quantity"`
	}
	type book struct {
		Price decimal.Decimal `json:"price"`
		Bids  []level         `json:"bids"`
		Asks  []level         `json:"asks"`
	}
	open := data[book](t, c.expect(http.MethodGet, "/api/v1/stocks/TCS/orderbook", nil, 200, ""))
	if len(open.Bids) != 10 || len(open.Asks) != 10 || !open.Bids[0].Price.LessThan(open.Price) || !open.Asks[0].Price.GreaterThan(open.Price) {
		t.Errorf("book = %+v", open)
	}

	type tapeEntry struct {
		At       time.Time       `json:"simulated_at"`
		Price    decimal.Decimal `json:"price"`
		Quantity int64           `json:"quantity"`
	}
	tape := data[[]tapeEntry](t, c.expect(http.MethodGet, "/api/v1/stocks/TCS/trades?limit=3", nil, 200, ""))
	if len(tape) != 3 || !tape[0].At.Equal(engine.At()) || !tape[0].Price.Equal(tcs.Price) || !tape[0].At.After(tape[1].At) {
		t.Errorf("tape = %+v", tape)
	}

	for _, path := range []string{"", "/history", "/orderbook", "/trades"} {
		c.expect(http.MethodGet, "/api/v1/stocks/NOPE"+path, nil, 404, "STOCK_NOT_FOUND")
		c.expect(http.MethodGet, "/api/v1/stocks/%00"+path, nil, 404, "STOCK_NOT_FOUND")
	}
	c.expect(http.MethodGet, "/api/v1/stocks/TCS/history?timeframe=2h", nil, 422, "timeframe")
	c.token = ""
	c.expect(http.MethodGet, "/api/v1/stocks", nil, 401, "UNAUTHENTICATED")
}

func TestMarketEvents(t *testing.T) {
	t.Parallel()
	app, _ := tradingApplication(t, 0)
	if _, err := app.Pool.Exec(t.Context(), `
		INSERT INTO market_events (symbol, headline, impact, duration_minutes, started_at) VALUES
			('TCS', 'TCS wins a contract', 0.0125, 10, '2030-01-01'), (NULL, 'Inflation eases', -0.002, 5, '2030-01-02')`); err != nil {
		t.Fatal(err)
	}
	c, _ := app.register(t)
	type event struct {
		Symbol   *string `json:"symbol"`
		Headline string  `json:"headline"`
		Impact   string  `json:"impact_percent"`
	}
	events := data[[]event](t, c.expect(http.MethodGet, "/api/v1/market/events?limit=2", nil, 200, `"total"`))
	if len(events) != 2 || events[0].Symbol != nil || events[0].Impact != "-0.20" || events[1].Headline != "TCS wins a contract" || events[1].Impact != "1.25" {
		t.Errorf("events = %+v", events)
	}
	for _, event := range data[[]event](t, c.expect(http.MethodGet, "/api/v1/market/events?symbol=tcs", nil, 200, "")) {
		if event.Symbol == nil || *event.Symbol != "TCS" {
			t.Errorf("event = %+v", event)
		}
	}
}
