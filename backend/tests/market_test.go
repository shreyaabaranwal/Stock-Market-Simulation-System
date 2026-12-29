package tests

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/market"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/simulation"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/tests/testdb"
)

var (
	seedDay      = time.Date(2026, 1, 12, 12, 0, 0, 0, simulation.IST)
	pace         = market.Pace{Tick: time.Minute, Closed: time.Minute}
	shortHistory = market.History{Seed: 42, Today: seedDay, Days: 12, MinuteDays: 2}
)

const (
	fingerprint = `
		SELECT md5(string_agg(line, E'\n' ORDER BY line)) FROM (
			SELECT c::text AS line FROM candles c
			UNION ALL SELECT q::text FROM stock_quotes q
			UNION ALL SELECT concat(symbol, headline, impact, duration_minutes, started_at) FROM market_events
			UNION ALL SELECT m::text FROM market_ticks m
			UNION ALL SELECT concat(seed, step, simulated_at, phase, regime, engine, index_divisor) FROM market_state
		) lines`
	ticksToOpen = 61
)

func seeded(t *testing.T, history market.History) testdb.Database {
	t.Helper()
	db := migrated(t)
	if err := market.Seed(t.Context(), db.Pool, history, silent); err != nil {
		t.Fatal(err)
	}
	return db
}

func text(t *testing.T, db testdb.Database, query string) string {
	t.Helper()
	var value string
	if err := db.Pool.QueryRow(t.Context(), query).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func connect(t *testing.T, db testdb.Database) *pgx.Conn {
	t.Helper()
	pooled, err := db.Pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	conn := pooled.Hijack()
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

func engineFor(t *testing.T, db testdb.Database) *market.Engine {
	t.Helper()
	engine, err := market.LoadEngine(t.Context(), connect(t, db), pace)
	if err != nil {
		t.Fatal(err)
	}
	return engine
}

func advance(t *testing.T, engine *market.Engine, ticks int) {
	t.Helper()
	for range ticks {
		if _, err := engine.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

func storedCandles(t *testing.T, db testdb.Database, symbol string, timeframe simulation.Timeframe) []simulation.Candle {
	t.Helper()
	rows, err := db.Pool.Query(t.Context(), `
		SELECT started_at, open, high, low, close, volume FROM candles
		WHERE symbol = $1 AND timeframe = $2 ORDER BY started_at`, symbol, string(timeframe))
	if err != nil {
		t.Fatal(err)
	}
	candles, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (simulation.Candle, error) {
		var c simulation.Candle
		err := row.Scan(&c.Start, &c.Open, &c.High, &c.Low, &c.Close, &c.Volume)
		return c, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return candles
}

func sameCandle(a, b simulation.Candle) bool {
	return a.Start.Equal(b.Start) && a.Open.Equal(b.Open) && a.High.Equal(b.High) &&
		a.Low.Equal(b.Low) && a.Close.Equal(b.Close) && a.Volume == b.Volume
}

func TestSeededHistoryIsCompleteAndAgrees(t *testing.T) {
	t.Parallel()
	db := seeded(t, market.FullHistory(7, seedDay))
	before := text(t, db, fingerprint)
	if err := market.Seed(t.Context(), db.Pool, market.FullHistory(8, seedDay), silent); err != nil {
		t.Fatal(err)
	}
	if text(t, db, fingerprint) != before {
		t.Fatal("seeding twice changed the market")
	}
	rows, err := db.Pool.Query(t.Context(), "SELECT symbol FROM stocks")
	if err != nil {
		t.Fatal(err)
	}
	symbols, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(symbols) < 15 {
		t.Fatalf("only %d stocks", len(symbols))
	}
	for _, symbol := range symbols {
		days := storedCandles(t, db, symbol, simulation.Day)
		minutes := storedCandles(t, db, symbol, simulation.Minute)
		if len(days) != 252 || len(minutes) != 5*simulation.SessionMinutes {
			t.Fatalf("%s has %d days and %d minutes", symbol, len(days), len(minutes))
		}
		for i, fromMinutes := range simulation.Aggregate(minutes, simulation.Day) {
			if stored := days[len(days)-5+i]; !sameCandle(stored, fromMinutes) {
				t.Fatalf("%s: day %+v, from minutes %+v", symbol, stored, fromMinutes)
			}
		}
		if first := days[0].Start; first.After(seedDay.AddDate(0, -11, 0)) {
			t.Fatalf("history starts on %s", first)
		}
		for i := 1; i < len(days); i++ {
			if gap := days[i].Open.Div(days[i-1].Close).InexactFloat64(); gap < 0.95 || gap > 1.05 {
				t.Fatalf("%s jumps by %.3f on %s", symbol, gap, days[i].Start)
			}
		}
	}
	for _, name := range []string{"RELIANCE", "TCS", "INFY", "HDFCBANK", "ICICIBANK", "SBIN", "ITC", "WIPRO", "BHARTIARTL", "TATAMOTORS"} {
		if count(t, db, "SELECT count(*) FROM stock_quotes WHERE symbol = '"+name+"'") != 1 {
			t.Errorf("%s has no quote", name)
		}
	}
}

func TestARestartedMarketMatchesAnUninterruptedOne(t *testing.T) {
	t.Parallel()
	const total = ticksToOpen + 250
	steady, interrupted := seeded(t, shortHistory), seeded(t, shortHistory)
	if text(t, steady, fingerprint) != text(t, interrupted, fingerprint) {
		t.Fatal("the same seed created two different histories")
	}
	advance(t, engineFor(t, steady), total)

	for _, ticks := range []int{1, ticksToOpen, 2, 101, total - ticksToOpen - 104} {
		advance(t, engineFor(t, interrupted), ticks)
	}
	if text(t, steady, fingerprint) != text(t, interrupted, fingerprint) {
		t.Fatal("restarts changed the market")
	}
}

func TestSessionsOpenAndClose(t *testing.T) {
	t.Parallel()
	db := seeded(t, shortHistory)
	lastClose := text(t, db, "SELECT price::text FROM stock_quotes WHERE symbol = 'TCS'")
	engine := engineFor(t, db)

	advance(t, engine, 1)
	if engine.Phase() != simulation.PreMarket {
		t.Fatalf("phase = %s", engine.Phase())
	}
	if got := text(t, db, "SELECT concat(previous_close, open, volume, buy_liquidity) FROM stock_quotes WHERE symbol = 'TCS'"); got != lastClose+lastClose+"00" {
		t.Fatalf("pre-market quote = %s", got)
	}
	advance(t, engine, ticksToOpen-1)
	if engine.Phase() != simulation.Open {
		t.Fatalf("phase = %s", engine.Phase())
	}
	if closed := count(t, db, "SELECT count(*) FROM stock_quotes WHERE buy_liquidity = 0 OR sell_liquidity = 0"); closed != 0 {
		t.Fatalf("%d stocks have no liquidity while open", closed)
	}

	advance(t, engine, simulation.TicksPerSession)
	if engine.Phase() != simulation.Closed {
		t.Fatalf("phase = %s", engine.Phase())
	}
	if open := count(t, db, "SELECT count(*) FROM stock_quotes WHERE buy_liquidity > 0"); open != 0 {
		t.Fatalf("%d stocks trade while closed", open)
	}
	minutes := storedCandles(t, db, "TCS", simulation.Minute)
	days := storedCandles(t, db, "TCS", simulation.Day)
	aggregated := simulation.Aggregate(minutes, simulation.Day)
	if len(minutes) != 3*simulation.SessionMinutes || !sameCandle(aggregated[len(aggregated)-1], days[len(days)-1]) {
		t.Fatal("the live session's minutes do not add up to its day")
	}
	if got := text(t, db, "SELECT concat_ws('|', open, high, low, price, volume) FROM stock_quotes WHERE symbol = 'TCS'"); got !=
		text(t, db, "SELECT concat_ws('|', open, high, low, close, volume) FROM candles WHERE symbol = 'TCS' AND timeframe = '1d' ORDER BY started_at DESC LIMIT 1") {
		t.Fatalf("quote %s differs from the day candle", got)
	}
}

func TestAStaleEngineCannotWrite(t *testing.T) {
	t.Parallel()
	db := seeded(t, shortHistory)
	active, stale := engineFor(t, db), engineFor(t, db)
	advance(t, active, 1)
	before := text(t, db, fingerprint)
	if _, err := stale.Tick(t.Context()); err == nil {
		t.Fatal("a second engine advanced the market")
	}
	if text(t, db, fingerprint) != before {
		t.Fatal("the refused tick left changes")
	}
}

func TestOnlyOneWorkerIsActiveAndAnotherTakesOver(t *testing.T) {
	t.Parallel()
	db := seeded(t, shortHistory)
	quick := market.Pace{Tick: 5 * time.Millisecond, Closed: 5 * time.Millisecond}
	type worker struct {
		ticks chan time.Time
		stop  context.CancelFunc
		done  chan error
	}
	launch := func() worker {
		ctx, stop := context.WithCancel(t.Context())
		w := worker{ticks: make(chan time.Time, 100_000), stop: stop, done: make(chan error, 1)}
		runner := market.NewRunner(db.Pool, quick, silent, func(_ context.Context, tick market.Tick) error {
			w.ticks <- tick.At
			return nil
		})
		go func() { w.done <- runner.Run(ctx) }()
		return w
	}
	wait := func(w worker) time.Time {
		t.Helper()
		select {
		case at := <-w.ticks:
			return at
		case <-time.After(10 * time.Second):
			t.Fatal("no tick arrived")
			return time.Time{}
		}
	}
	first := launch()
	wait(first)
	second := launch()
	for range 40 {
		wait(first)
	}
	if len(second.ticks) != 0 {
		t.Fatal("two workers were active")
	}
	first.stop()
	if err := <-first.done; err != nil {
		t.Fatal(err)
	}
	last := wait(second)
	for len(first.ticks) > 0 {
		if at := <-first.ticks; !at.Before(last) {
			t.Fatal("the second worker repeated a tick")
		}
	}
	second.stop()
	if err := <-second.done; err != nil {
		t.Fatal(err)
	}
}

func TestWorkerNeedsMarketData(t *testing.T) {
	t.Parallel()
	db := migrated(t)
	if _, err := market.LoadEngine(t.Context(), connect(t, db), pace); err == nil {
		t.Fatal("an empty database was accepted")
	}
}
