package database

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/config"
)

func OpenPostgres(
	ctx context.Context, settings config.Postgres, adjust ...func(*pgxpool.Config),
) (*pgxpool.Pool, error) {
	address := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(settings.User, settings.Password.Reveal()),
		Host:   net.JoinHostPort(settings.Host, strconv.Itoa(settings.Port)),
		Path:   settings.Database,
		RawQuery: url.Values{
			"sslmode":         {settings.SSLMode},
			"connect_timeout": {"5"},
		}.Encode(),
	}
	poolConfig, err := pgxpool.ParseConfig(address.String())
	if err != nil {
		return nil, fmt.Errorf("parse postgres settings: %w", err)
	}
	for _, change := range adjust {
		change(poolConfig)
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool: %w", err)
	}
	return pool, nil
}
