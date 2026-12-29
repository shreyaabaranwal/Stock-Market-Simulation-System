package market

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/database"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/simulation"
)

const (
	liquidityDivisor    = 10
	minuteCandleHistory = 45 * 24 * time.Hour
	tapeHistory         = 24 * time.Hour
)

var errStateChanged = errors.New("another worker changed the market state")

type Tick struct {
	At     time.Time
	Phase  simulation.Phase
	Quotes []simulation.Quote
	Events []simulation.Event
}

type Engine struct {
	pace  Pace
	conn  *pgx.Conn
	model *simulation.Model
	state simulation.State
	at    time.Time
	phase simulation.Phase
}

func LoadEngine(ctx context.Context, conn *pgx.Conn, pace Pace) (*Engine, error) {
	stocks, err := loadStocks(ctx, conn)
	if err != nil {
		return nil, err
	}
	engine := &Engine{conn: conn, pace: pace}
	var seed int64
	var saved []byte
	err = conn.QueryRow(ctx, "SELECT seed, simulated_at, phase, engine FROM market_state").
		Scan(&seed, &engine.at, &engine.phase, &saved)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errors.New("there is no market data, run the migrate program first")
	}
	if err != nil {
		return nil, fmt.Errorf("load market state: %w", err)
	}
	if err := json.Unmarshal(saved, &engine.state); err != nil {
		return nil, fmt.Errorf("decode price model: %w", err)
	}
	if seed < 0 {
		return nil, errors.New("the market seed is invalid")
	}
	engine.model = simulation.NewModel(uint64(seed), stocks)
	return engine, nil
}

func (e *Engine) At() time.Time {
	return e.at
}

func (e *Engine) Phase() simulation.Phase {
	return e.phase
}

func (e *Engine) Tick(ctx context.Context) (Tick, error) {
	at := simulation.NextTick(e.at)
	tick := Tick{At: at, Phase: simulation.PhaseAt(at)}
	next := e.state
	if tick.Phase == simulation.Open {
		advanced, err := e.model.Advance(e.state, at, simulation.TickLength)
		if err != nil {
			return Tick{}, fmt.Errorf("advance prices: %w", err)
		}
		next, tick.Quotes, tick.Events = advanced.State, advanced.Quotes, advanced.Events
	}

	err := pgx.BeginFunc(ctx, e.conn, func(tx pgx.Tx) error {
		if err := e.saveState(ctx, tx, tick, next); err != nil {
			return err
		}
		if err := storeEvents(ctx, tx, tick.Events); err != nil {
			return err
		}
		switch {
		case tick.Phase == simulation.Open:
			return saveTrading(ctx, tx, at, next.Step, tick.Quotes)
		case tick.Phase == simulation.PreMarket && e.phase == simulation.Closed:
			return startSession(ctx, tx, at)
		case tick.Phase == simulation.Closed:
			return stopLiquidity(ctx, tx)
		default:
			return nil
		}
	})
	if err != nil {
		return Tick{}, err
	}
	e.state, e.at, e.phase = next, at, tick.Phase
	return tick, nil
}

func (e *Engine) saveState(ctx context.Context, tx pgx.Tx, tick Tick, next simulation.State) error {
	encoded, err := json.Marshal(next)
	if err != nil {
		return fmt.Errorf("encode price model: %w", err)
	}
	updated, err := tx.Exec(ctx, `
		UPDATE market_state
		SET step = $1, simulated_at = $2, phase = $3, regime = $4, engine = $5, updated_at = now(),
			next_tick_at = clock_timestamp() + make_interval(secs => $7)
		WHERE simulated_at = $6`,
		database.Bigint(next.Step), tick.At, string(tick.Phase), string(next.Regime), encoded, e.at,
		e.pace.after(tick.Phase).Seconds())
	if err != nil {
		return fmt.Errorf("save market state: %w", err)
	}
	if updated.RowsAffected() != 1 {
		return errStateChanged
	}
	return nil
}

func saveTrading(ctx context.Context, tx pgx.Tx, at time.Time, step uint64, quotes []simulation.Quote) error {
	batch := &pgx.Batch{}
	for _, quote := range quotes {
		if quote.Volume > 0 {
			batch.Queue(`
				INSERT INTO market_ticks (symbol, simulated_at, side, price, quantity)
				SELECT symbol, $2, CASE WHEN $3 >= price THEN 'BUY' ELSE 'SELL' END, $3, $4
				FROM stock_quotes WHERE symbol = $1`,
				quote.Symbol, at, quote.Price, quote.Volume)
		}
		batch.Queue(`
			UPDATE stock_quotes
			SET price = $2,
				open = CASE WHEN volume = 0 THEN $2 ELSE open END,
				high = CASE WHEN volume = 0 THEN $2 ELSE GREATEST(high, $2) END,
				low = CASE WHEN volume = 0 THEN $2 ELSE LEAST(low, $2) END,
				volume = volume + $3, buy_liquidity = $4, sell_liquidity = $4, step = $5
			WHERE symbol = $1`,
			quote.Symbol, quote.Price, quote.Volume, quote.Volume/liquidityDivisor, database.Bigint(step))
		for _, timeframe := range []simulation.Timeframe{simulation.Minute, simulation.Day} {
			batch.Queue(`
				INSERT INTO candles (symbol, timeframe, started_at, open, high, low, close, volume)
				VALUES ($1, $2, $3, $4, $4, $4, $4, $5)
				ON CONFLICT (symbol, timeframe, started_at) DO UPDATE
				SET high = GREATEST(candles.high, excluded.high), low = LEAST(candles.low, excluded.low),
					close = excluded.close, volume = candles.volume + excluded.volume`,
				quote.Symbol, string(timeframe), timeframe.BucketStart(at), quote.Price, quote.Volume)
		}
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("save prices: %w", err)
	}
	return nil
}

func startSession(ctx context.Context, tx pgx.Tx, at time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE stock_quotes
		SET previous_close = price, open = price, high = price, low = price,
			volume = 0, buy_liquidity = 0, sell_liquidity = 0`)
	if err != nil {
		return fmt.Errorf("start session: %w", err)
	}
	_, err = tx.Exec(ctx, "DELETE FROM candles WHERE timeframe = '1m' AND started_at < $1", at.Add(-minuteCandleHistory))
	if err != nil {
		return fmt.Errorf("remove old minute candles: %w", err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM market_ticks WHERE simulated_at < $1", at.Add(-tapeHistory)); err != nil {
		return fmt.Errorf("remove old trades from the tape: %w", err)
	}
	return nil
}

func stopLiquidity(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, "UPDATE stock_quotes SET buy_liquidity = 0, sell_liquidity = 0"); err != nil {
		return fmt.Errorf("close session: %w", err)
	}
	return nil
}
