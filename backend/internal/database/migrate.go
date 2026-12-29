package database

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

const (
	lockRetrySeconds = 1
	lockMaxAttempts  = 120
)

func Migrate(ctx context.Context, pool *pgxpool.Pool, files fs.FS, logger *slog.Logger) (err error) {
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(lockRetrySeconds, lockMaxAttempts))
	if err != nil {
		return fmt.Errorf("create migration lock: %w", err)
	}
	connection := stdlib.OpenDBFromPool(pool)
	defer func() { err = errors.Join(err, connection.Close()) }()

	provider, err := goose.NewProvider(goose.DialectPostgres, connection, files, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("load migrations: %w", err)
	}
	results, err := provider.Up(ctx)
	for _, result := range results {
		logger.InfoContext(ctx, "migration applied", "file", result.Source.Path, "duration", result.Duration)
	}
	if err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	logger.InfoContext(ctx, "database is up to date", "applied", len(results))
	return nil
}
