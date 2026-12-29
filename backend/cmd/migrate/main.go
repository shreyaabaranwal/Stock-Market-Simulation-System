package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/config"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/database"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/migrations"
)

func main() {
	if err := run(); err != nil {
		slog.Error("migrate failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	settings, err := config.LoadMigrate(os.LookupEnv)
	if err != nil {
		return err
	}
	pool, err := database.OpenPostgres(ctx, settings.Postgres)
	if err != nil {
		return err
	}
	defer pool.Close()
	return database.Migrate(ctx, pool, migrations.Files, settings.Runtime.NewLogger(os.Stdout))
}
