package market

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/database"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/simulation"
)

//go:embed catalogue.json
var catalogueFile []byte

const (
	historyStep  = 15 * time.Minute
	seedLockID   = 7_304_001
	startingBase = 10_000
)

type listing struct {
	Symbol             string          `json:"symbol"`
	Name               string          `json:"name"`
	Sector             string          `json:"sector"`
	Description        string          `json:"description"`
	Price              decimal.Decimal `json:"price"`
	TickSize           decimal.Decimal `json:"tick_size"`
	Beta               decimal.Decimal `json:"beta"`
	AnnualVolatility   decimal.Decimal `json:"annual_volatility"`
	AverageDailyVolume int64           `json:"average_daily_volume"`
	SharesOutstanding  int64           `json:"shares_outstanding"`
	EarningsPerShare   decimal.Decimal `json:"earnings_per_share"`
	BookValuePerShare  decimal.Decimal `json:"book_value_per_share"`
	DividendPerShare   decimal.Decimal `json:"dividend_per_share"`
	DebtToEquity       decimal.Decimal `json:"debt_to_equity"`
}

type History struct {
	Seed       uint32
	Today      time.Time
	Days       int
	MinuteDays int
}

func FullHistory(seed uint32, today time.Time) History {
	return History{Seed: seed, Today: today, Days: 252, MinuteDays: 5}
}

func Seed(ctx context.Context, pool *pgxpool.Pool, history History, logger *slog.Logger) error {
	var listings []listing
	if err := json.Unmarshal(catalogueFile, &listings); err != nil {
		return fmt.Errorf("read stock catalogue: %w", err)
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", seedLockID); err != nil {
			return fmt.Errorf("lock seeding: %w", err)
		}
		var seeded bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM market_state)").Scan(&seeded); err != nil {
			return fmt.Errorf("check for market data: %w", err)
		}
		if seeded {
			logger.InfoContext(ctx, "market data already exists")
			return nil
		}
		return createMarket(ctx, tx, listings, history, logger)
	})
}

func createMarket(ctx context.Context, tx pgx.Tx, listings []listing, history History, logger *slog.Logger) error {
	starting := make(map[string]decimal.Decimal, len(listings))
	worth := decimal.Zero
	for _, l := range listings {
		_, err := tx.Exec(ctx, `
			INSERT INTO stocks (symbol, name, sector, description, tick_size, beta, annual_volatility,
				average_daily_volume, shares_outstanding, earnings_per_share, book_value_per_share,
				dividend_per_share, debt_to_equity)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			l.Symbol, l.Name, l.Sector, l.Description, l.TickSize, l.Beta, l.AnnualVolatility,
			l.AverageDailyVolume, l.SharesOutstanding, l.EarningsPerShare, l.BookValuePerShare,
			l.DividendPerShare, l.DebtToEquity)
		if err != nil {
			return fmt.Errorf("add stock %s: %w", l.Symbol, err)
		}
		starting[l.Symbol] = l.Price
		worth = worth.Add(l.Price.Mul(decimal.NewFromInt(l.SharesOutstanding)))
	}
	stocks, err := loadStocks(ctx, tx)
	if err != nil {
		return err
	}
	generated, err := generate(stocks, starting, history)
	if err != nil {
		return err
	}
	if err := generated.store(ctx, tx, stocks, history.Seed, worth.Div(decimal.NewFromInt(startingBase))); err != nil {
		return err
	}
	logger.InfoContext(ctx, "market data created", "stocks", len(stocks),
		"first_day", generated.firstDay.Format(time.DateOnly), "last_day", generated.closedAt.Format(time.DateOnly))
	return nil
}

type generatedHistory struct {
	firstDay time.Time
	closedAt time.Time
	state    simulation.State
	days     map[string][]simulation.Candle
	minutes  map[string][]simulation.Candle
	events   []simulation.Event
}

func generate(stocks []simulation.Stock, starting map[string]decimal.Decimal, history History) (generatedHistory, error) {
	model := simulation.NewModel(uint64(history.Seed), stocks)
	prices := make([]float64, len(stocks))
	for i, stock := range stocks {
		prices[i] = starting[stock.Symbol].InexactFloat64()
	}
	state, err := model.Start(prices)
	if err != nil {
		return generatedHistory{}, fmt.Errorf("start price model: %w", err)
	}

	sessions := make([]time.Time, history.Days)
	day := history.Today
	for i := range sessions {
		day = simulation.PreviousTradingDay(day)
		sessions[len(sessions)-1-i] = day
	}
	result := generatedHistory{
		firstDay: sessions[0],
		closedAt: simulation.SessionClose(sessions[len(sessions)-1]),
		days:     map[string][]simulation.Candle{},
		minutes:  map[string][]simulation.Candle{},
	}
	for i, session := range sessions {
		detailed := i >= len(sessions)-history.MinuteDays
		length := historyStep
		if detailed {
			length = simulation.TickLength
		}
		ticks := map[string][]simulation.Candle{}
		for at := session; at.Before(simulation.SessionClose(session)); at = at.Add(length) {
			advanced, err := model.Advance(state, at, length)
			if err != nil {
				return generatedHistory{}, fmt.Errorf("simulate history: %w", err)
			}
			state = advanced.State
			result.events = append(result.events, advanced.Events...)
			for _, quote := range advanced.Quotes {
				ticks[quote.Symbol] = append(ticks[quote.Symbol], simulation.NewCandle(at, quote.Price, quote.Volume))
			}
		}
		for symbol, traded := range ticks {
			minutes := simulation.Aggregate(traded, simulation.Minute)
			if detailed {
				result.minutes[symbol] = append(result.minutes[symbol], minutes...)
			}
			result.days[symbol] = append(result.days[symbol], simulation.Aggregate(minutes, simulation.Day)...)
		}
	}
	result.state = state
	return result, nil
}

func (g generatedHistory) store(
	ctx context.Context, tx pgx.Tx, stocks []simulation.Stock, seed uint32, divisor decimal.Decimal,
) error {
	var rows [][]any
	for _, stock := range stocks {
		for timeframe, candles := range map[simulation.Timeframe][]simulation.Candle{
			simulation.Day: g.days[stock.Symbol], simulation.Minute: g.minutes[stock.Symbol],
		} {
			for _, c := range candles {
				rows = append(rows, []any{stock.Symbol, string(timeframe), c.Start, c.Open, c.High, c.Low, c.Close, c.Volume})
			}
		}
	}
	columns := []string{"symbol", "timeframe", "started_at", "open", "high", "low", "close", "volume"}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"candles"}, columns, pgx.CopyFromRows(rows)); err != nil {
		return fmt.Errorf("store candles: %w", err)
	}
	for _, stock := range stocks {
		candles := g.days[stock.Symbol]
		last := candles[len(candles)-1]
		previousClose := last.Open
		if len(candles) > 1 {
			previousClose = candles[len(candles)-2].Close
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO stock_quotes (symbol, price, previous_close, open, high, low, volume, buy_liquidity, sell_liquidity, step)
			VALUES ($1, $2, $3, $4, $5, $6, $7, 0, 0, $8)`,
			stock.Symbol, last.Close, previousClose, last.Open, last.High, last.Low, last.Volume, database.Bigint(g.state.Step))
		if err != nil {
			return fmt.Errorf("store quote for %s: %w", stock.Symbol, err)
		}
	}
	if err := storeEvents(ctx, tx, g.events); err != nil {
		return err
	}
	engine, err := json.Marshal(g.state)
	if err != nil {
		return fmt.Errorf("encode price model: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO market_state (seed, step, simulated_at, phase, regime, engine, index_divisor)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		int64(seed), database.Bigint(g.state.Step), g.closedAt, string(simulation.Closed), string(g.state.Regime), engine, divisor)
	if err != nil {
		return fmt.Errorf("store market state: %w", err)
	}
	return nil
}
