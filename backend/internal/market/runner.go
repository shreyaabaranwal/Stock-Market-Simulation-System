package market

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/simulation"
)

const (
	workerLockID = 7_304_002
	retryDelay   = time.Second
	tickTimeout  = 10 * time.Second
)

type Pace struct {
	Tick   time.Duration
	Closed time.Duration
}

func (p Pace) after(phase simulation.Phase) time.Duration {
	if phase == simulation.Closed {
		return p.Closed
	}
	return p.Tick
}

type Runner struct {
	pool      *pgxpool.Pool
	pace      Pace
	logger    *slog.Logger
	afterTick func(ctx context.Context, tick Tick) error
}

func NewRunner(
	pool *pgxpool.Pool, pace Pace, logger *slog.Logger, afterTick func(ctx context.Context, tick Tick) error,
) *Runner {
	return &Runner{pool: pool, pace: pace, logger: logger, afterTick: afterTick}
}

func (r *Runner) Run(ctx context.Context) error {
	waiting := false
	for {
		leading, err := r.lead(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			r.logger.ErrorContext(ctx, "worker interrupted, will retry", "error", err)
		} else if !leading && !waiting {
			r.logger.InfoContext(ctx, "another worker is active, waiting")
		}
		waiting = !leading
		if !pause(ctx, retryDelay) {
			return nil
		}
	}
}

func (r *Runner) lead(ctx context.Context) (leading bool, err error) {
	pooled, err := r.pool.Acquire(ctx)
	if err != nil {
		return false, fmt.Errorf("connect to postgres: %w", err)
	}
	conn := pooled.Hijack()
	defer func() {
		closing, cancel := context.WithTimeout(context.WithoutCancel(ctx), tickTimeout)
		defer cancel()
		err = errors.Join(err, conn.Close(closing))
	}()
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", workerLockID).Scan(&leading); err != nil {
		return false, fmt.Errorf("take worker lock: %w", err)
	}
	if !leading {
		return false, nil
	}
	return true, r.drive(ctx, conn)
}

func (r *Runner) drive(ctx context.Context, conn *pgx.Conn) error {
	engine, err := LoadEngine(ctx, conn, r.pace)
	if err != nil {
		return err
	}
	r.logger.InfoContext(ctx, "market resumed", "simulated_at", engine.At().In(simulation.IST), "phase", engine.Phase())
	due := time.Now()
	for {
		phase := engine.Phase()
		if err := r.tick(ctx, engine); err != nil {
			return err
		}
		if engine.Phase() != phase {
			r.logger.InfoContext(ctx, "market phase changed",
				"simulated_at", engine.At().In(simulation.IST), "phase", engine.Phase())
		}
		wait := r.pace.after(engine.Phase())
		due = due.Add(wait)
		if late := time.Since(due); late > wait {
			due = time.Now()
		}
		if !pause(ctx, time.Until(due)) {
			return nil
		}
	}
}

func (r *Runner) tick(ctx context.Context, engine *Engine) error {
	limited, cancel := context.WithTimeout(context.WithoutCancel(ctx), tickTimeout)
	defer cancel()
	tick, err := engine.Tick(limited)
	if err != nil {
		return fmt.Errorf("market tick: %w", err)
	}
	return r.afterTick(limited, tick)
}

func pause(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
		return ctx.Err() == nil
	case <-ctx.Done():
		return false
	}
}
