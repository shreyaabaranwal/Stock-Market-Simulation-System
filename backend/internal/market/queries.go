package market

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/apperr"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/database"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/httpx"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/matching"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/simulation"
)

const (
	staleAfter             = "10 seconds"
	minimumIndexMembers    = 3
	relatedCompanies       = 5
	sessionsInYear         = 252
	MarketIndex            = "MarketLab Index"
	quoteColumns           = "s.symbol, s.name, s.sector, q.price, q.previous_close, q.open, q.high, q.low, q.volume, s.shares_outstanding"
	quoteTables            = "stocks s JOIN stock_quotes q USING (symbol)"
	changeRatio            = "(q.price - q.previous_close) / q.previous_close"
	percentPlaces          = 2
	ratioPlaces            = 2
	hoursSourceRows        = 60
	fifteenMinuteSourceRow = 15
	fiveMinuteSourceRows   = 5
	weekSourceRows         = 5
	monthSourceRows        = 23
)

var (
	symbolPattern = regexp.MustCompile(`^[A-Z][A-Z0-9&-]{0,19}$`)
	hundred       = decimal.NewFromInt(100)
)

func NormaliseSymbol(symbol string) string {
	symbol = strings.ToUpper(strings.TrimSpace(symbol))
	if !symbolPattern.MatchString(symbol) {
		return ""
	}
	return symbol
}

type Reader struct {
	pool *pgxpool.Pool
}

func NewReader(pool *pgxpool.Pool) *Reader {
	return &Reader{pool: pool}
}

type Quoted struct {
	Symbol        string
	Name          string
	Sector        string
	Price         decimal.Decimal
	PreviousClose decimal.Decimal
	Open          decimal.Decimal
	High          decimal.Decimal
	Low           decimal.Decimal
	Volume        int64
	Shares        int64
}

func (q Quoted) Change() decimal.Decimal {
	return q.Price.Sub(q.PreviousClose)
}

func (q Quoted) ChangePercent() decimal.Decimal {
	return q.Change().Mul(hundred).DivRound(q.PreviousClose, percentPlaces)
}

func (q Quoted) MarketCap() decimal.Decimal {
	return q.Price.Mul(decimal.NewFromInt(q.Shares))
}

func scanQuoted(row pgx.CollectableRow) (Quoted, error) {
	var q Quoted
	err := row.Scan(&q.Symbol, &q.Name, &q.Sector, &q.Price, &q.PreviousClose, &q.Open, &q.High, &q.Low, &q.Volume, &q.Shares)
	return q, err
}

type Status struct {
	At     time.Time
	Phase  simulation.Phase
	Regime simulation.Regime
	Live   bool
}

func (r *Reader) Status(ctx context.Context) (Status, error) {
	return ReadStatus(ctx, r.pool)
}

func ReadStatus(ctx context.Context, db database.Querier) (Status, error) {
	var s Status
	err := db.QueryRow(ctx, `
		SELECT simulated_at, phase, regime, now() < next_tick_at + $1::interval FROM market_state`, staleAfter).
		Scan(&s.At, &s.Phase, &s.Regime, &s.Live)
	if err != nil {
		return Status{}, fmt.Errorf("read market status: %w", err)
	}
	return s, nil
}

type Index struct {
	Name          string
	Value         decimal.Decimal
	PreviousClose decimal.Decimal
}

func (i Index) Change() decimal.Decimal {
	return i.Value.Sub(i.PreviousClose)
}

func (i Index) ChangePercent() decimal.Decimal {
	return i.Change().Mul(hundred).DivRound(i.PreviousClose, percentPlaces)
}

func (r *Reader) Indices(ctx context.Context) ([]Index, error) {
	rows, err := r.pool.Query(ctx, `
		WITH worth AS (
			SELECT s.sector, q.price * s.shares_outstanding AS now, q.previous_close * s.shares_outstanding AS before,
				first.open * s.shares_outstanding AS start
			FROM stocks s JOIN stock_quotes q USING (symbol)
			CROSS JOIN LATERAL (
				SELECT open FROM candles c WHERE c.symbol = s.symbol AND timeframe = '1d' ORDER BY started_at LIMIT 1
			) first
		), indices AS (
			SELECT 0 AS position, $1::text AS name,
				SUM(now) / (SELECT index_divisor FROM market_state) AS value,
				SUM(before) / (SELECT index_divisor FROM market_state) AS previous
			FROM worth
			UNION ALL
			SELECT 1, sector, $3::numeric * SUM(now) / SUM(start), $3::numeric * SUM(before) / SUM(start)
			FROM worth GROUP BY sector HAVING COUNT(*) >= $2
		)
		SELECT name, ROUND(value, 2), ROUND(previous, 2) FROM indices ORDER BY position, name`,
		MarketIndex, minimumIndexMembers, startingBase)
	if err != nil {
		return nil, fmt.Errorf("read indices: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Index, error) {
		var i Index
		err := row.Scan(&i.Name, &i.Value, &i.PreviousClose)
		return i, err
	})
}

type Breadth struct {
	Advancing int
	Declining int
	Unchanged int
}

func (r *Reader) Breadth(ctx context.Context) (Breadth, error) {
	var b Breadth
	err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*) FILTER (WHERE price > previous_close), COUNT(*) FILTER (WHERE price < previous_close),
			COUNT(*) FILTER (WHERE price = previous_close) FROM stock_quotes`).
		Scan(&b.Advancing, &b.Declining, &b.Unchanged)
	if err != nil {
		return Breadth{}, fmt.Errorf("read market breadth: %w", err)
	}
	return b, nil
}

type Ranking string

const (
	Gainers    Ranking = "gainers"
	Losers     Ranking = "losers"
	MostActive Ranking = "active"
)

var rankings = map[Ranking]string{
	Gainers:    "WHERE q.price > q.previous_close ORDER BY " + changeRatio + " DESC, s.symbol",
	Losers:     "WHERE q.price < q.previous_close ORDER BY " + changeRatio + ", s.symbol",
	MostActive: "WHERE q.volume > 0 ORDER BY q.price * q.volume DESC, s.symbol",
}

func (r *Reader) Ranked(ctx context.Context, ranking Ranking, limit int) ([]Quoted, error) {
	rows, err := r.pool.Query(ctx, "SELECT "+quoteColumns+" FROM "+quoteTables+" "+rankings[ranking]+" LIMIT $1", limit)
	if err != nil {
		return nil, fmt.Errorf("rank stocks: %w", err)
	}
	return pgx.CollectRows(rows, scanQuoted)
}

var sortColumns = map[string]string{
	"symbol": "s.symbol", "name": "s.name", "sector": "s.sector", "price": "q.price",
	"change": changeRatio, "volume": "q.volume", "market_cap": "q.price * s.shares_outstanding",
}

type Search struct {
	Text       string
	Sector     string
	Sort       string
	Descending bool
	Page       httpx.Page
}

func (r *Reader) Search(ctx context.Context, search Search) ([]Quoted, int, error) {
	const filter = ` WHERE ($1 = '' OR strpos(lower(s.symbol), lower($1)) > 0 OR strpos(lower(s.name), lower($1)) > 0)
		AND ($2 = '' OR s.sector = $2)`
	var total int
	if err := r.pool.QueryRow(ctx, "SELECT COUNT(*) FROM stocks s"+filter, search.Text, search.Sector).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count stocks: %w", err)
	}
	direction := " ASC"
	if search.Descending {
		direction = " DESC"
	}
	rows, err := r.pool.Query(ctx, "SELECT "+quoteColumns+" FROM "+quoteTables+filter+
		" ORDER BY "+sortColumns[search.Sort]+direction+", s.symbol LIMIT $3 OFFSET $4",
		search.Text, search.Sector, search.Page.Limit, search.Page.Offset)
	if err != nil {
		return nil, 0, fmt.Errorf("search stocks: %w", err)
	}
	stocks, err := pgx.CollectRows(rows, scanQuoted)
	return stocks, total, err
}

func (r *Reader) Sectors(ctx context.Context) ([]string, error) {
	rows, err := r.pool.Query(ctx, "SELECT DISTINCT sector FROM stocks ORDER BY sector")
	if err != nil {
		return nil, fmt.Errorf("read sectors: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

type Detail struct {
	Quoted
	Description      string
	TickSize         decimal.Decimal
	Beta             decimal.Decimal
	EarningsPerShare decimal.Decimal
	BookValue        decimal.Decimal
	Dividend         decimal.Decimal
	DebtToEquity     decimal.Decimal
	AverageVolume    int64
	YearHigh         decimal.Decimal
	YearLow          decimal.Decimal
	Related          []Quoted
}

func (d Detail) PriceToEarnings() *decimal.Decimal {
	if !d.EarningsPerShare.IsPositive() {
		return nil
	}
	ratio := d.Price.DivRound(d.EarningsPerShare, ratioPlaces)
	return &ratio
}

func (d Detail) PriceToBook() decimal.Decimal {
	return d.Price.DivRound(d.BookValue, ratioPlaces)
}

func (d Detail) DividendYield() decimal.Decimal {
	return d.Dividend.Mul(hundred).DivRound(d.Price, percentPlaces)
}

func (r *Reader) Detail(ctx context.Context, symbol string) (Detail, error) {
	var d Detail
	err := r.pool.QueryRow(ctx, `
		SELECT `+quoteColumns+`, s.description, s.tick_size, s.beta, s.earnings_per_share, s.book_value_per_share,
			s.dividend_per_share, s.debt_to_equity, s.average_daily_volume, year.high, year.low
		FROM `+quoteTables+` CROSS JOIN LATERAL (
			SELECT MAX(high) AS high, MIN(low) AS low FROM (
				SELECT high, low FROM candles c WHERE c.symbol = s.symbol AND timeframe = '1d'
				ORDER BY started_at DESC LIMIT $2
			) recent
		) year
		WHERE s.symbol = $1`, symbol, sessionsInYear).
		Scan(&d.Symbol, &d.Name, &d.Sector, &d.Price, &d.PreviousClose, &d.Open, &d.High, &d.Low, &d.Volume, &d.Shares,
			&d.Description, &d.TickSize, &d.Beta, &d.EarningsPerShare, &d.BookValue,
			&d.Dividend, &d.DebtToEquity, &d.AverageVolume, &d.YearHigh, &d.YearLow)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, apperr.StockNotFound()
	}
	if err != nil {
		return Detail{}, fmt.Errorf("read stock: %w", err)
	}
	rows, err := r.pool.Query(ctx, "SELECT "+quoteColumns+" FROM "+quoteTables+
		" WHERE s.sector = $1 AND s.symbol <> $2 ORDER BY q.price * s.shares_outstanding DESC LIMIT $3",
		d.Sector, symbol, relatedCompanies)
	if err != nil {
		return Detail{}, fmt.Errorf("read related companies: %w", err)
	}
	d.Related, err = pgx.CollectRows(rows, scanQuoted)
	return d, err
}

func (r *Reader) requireStock(ctx context.Context, symbol string) error {
	var exists bool
	if err := r.pool.QueryRow(ctx, "SELECT EXISTS (SELECT FROM stocks WHERE symbol = $1)", symbol).Scan(&exists); err != nil {
		return fmt.Errorf("find stock: %w", err)
	}
	if !exists {
		return apperr.StockNotFound()
	}
	return nil
}

func sourceRows(timeframe simulation.Timeframe) int {
	switch timeframe {
	case simulation.FiveMinutes:
		return fiveMinuteSourceRows
	case simulation.FifteenMinutes:
		return fifteenMinuteSourceRow
	case simulation.Hour:
		return hoursSourceRows
	case simulation.Week:
		return weekSourceRows
	case simulation.Month:
		return monthSourceRows
	default:
		return 1
	}
}

func (r *Reader) History(
	ctx context.Context, symbol string, timeframe simulation.Timeframe, limit int,
) ([]simulation.Candle, error) {
	if err := r.requireStock(ctx, symbol); err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT started_at, open, high, low, close, volume FROM candles
		WHERE symbol = $1 AND timeframe = $2 ORDER BY started_at DESC LIMIT $3`,
		symbol, string(timeframe.Source()), (limit+1)*sourceRows(timeframe))
	if err != nil {
		return nil, fmt.Errorf("read candles: %w", err)
	}
	source, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (simulation.Candle, error) {
		var c simulation.Candle
		err := row.Scan(&c.Start, &c.Open, &c.High, &c.Low, &c.Close, &c.Volume)
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("read candles: %w", err)
	}
	slices.Reverse(source)
	candles := simulation.Aggregate(source, timeframe)
	return candles[max(0, len(candles)-limit):], nil
}

type Book struct {
	Price decimal.Decimal
	Depth matching.Depth
}

func (r *Reader) Book(ctx context.Context, symbol string) (Book, error) {
	var price, tick decimal.Decimal
	var step, seed, liquidity int64
	err := r.pool.QueryRow(ctx, `
		SELECT q.price, s.tick_size, LEAST(q.buy_liquidity, q.sell_liquidity), q.step, m.seed + hashtext(q.symbol)::bigint + 2147483648
		FROM `+quoteTables+`, market_state m WHERE s.symbol = $1`, symbol).
		Scan(&price, &tick, &liquidity, &step, &seed)
	if errors.Is(err, pgx.ErrNoRows) {
		return Book{}, apperr.StockNotFound()
	}
	if err != nil {
		return Book{}, fmt.Errorf("read order book: %w", err)
	}
	return Book{Price: price, Depth: matching.SimulatedDepth(price, tick, liquidity, seed, step)}, nil
}

type Print struct {
	At       time.Time
	Side     string
	Price    decimal.Decimal
	Quantity int64
}

func (r *Reader) Tape(ctx context.Context, symbol string, limit int) ([]Print, error) {
	if err := r.requireStock(ctx, symbol); err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT simulated_at, side, price, quantity FROM market_ticks
		WHERE symbol = $1 ORDER BY simulated_at DESC LIMIT $2`, symbol, limit)
	if err != nil {
		return nil, fmt.Errorf("read recent trades: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Print, error) {
		var p Print
		err := row.Scan(&p.At, &p.Side, &p.Price, &p.Quantity)
		return p, err
	})
}

type News struct {
	ID       int64
	Symbol   *string
	Headline string
	Impact   decimal.Decimal
	Minutes  int
	At       time.Time
}

func (r *Reader) News(ctx context.Context, symbol string, page httpx.Page) ([]News, int, error) {
	const filter = " FROM market_events WHERE ($1 = '' OR symbol = $1)"
	var total int
	if err := r.pool.QueryRow(ctx, "SELECT COUNT(*)"+filter, symbol).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count market events: %w", err)
	}
	rows, err := r.pool.Query(ctx, "SELECT id, symbol, headline, impact, duration_minutes, started_at"+filter+
		" ORDER BY started_at DESC, id DESC LIMIT $2 OFFSET $3", symbol, page.Limit, page.Offset)
	if err != nil {
		return nil, 0, fmt.Errorf("read market events: %w", err)
	}
	news, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (News, error) {
		var n News
		err := row.Scan(&n.ID, &n.Symbol, &n.Headline, &n.Impact, &n.Minutes, &n.At)
		return n, err
	})
	return news, total, err
}
