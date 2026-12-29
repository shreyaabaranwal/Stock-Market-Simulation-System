package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/config"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/database"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/market"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/orders"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/simulation"
)

func main() {
	if err := run(); err != nil {
		slog.Error("worker failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	settings, err := config.LoadWorker(os.LookupEnv)
	if err != nil {
		return err
	}
	logger := settings.Runtime.NewLogger(os.Stdout)
	pool, err := database.OpenPostgres(ctx, settings.Postgres)
	if err != nil {
		return err
	}
	defer pool.Close()

	pace := market.Pace{
		Tick:   settings.SimulatedMinute / simulation.TicksPerMinute,
		Closed: settings.ClosedPeriod,
	}
	processor := orders.NewProcessor(pool, logger)
	runner := market.NewRunner(pool, pace, logger, func(ctx context.Context, tick market.Tick) error {
		return processor.AfterTick(ctx, tick.At, tick.Phase)
	})
	logger.InfoContext(ctx, "worker started", "simulated_minute", settings.SimulatedMinute, "closed_period", settings.ClosedPeriod)
	err = runner.Run(ctx)
	logger.InfoContext(ctx, "worker stopped")
	return err
}
