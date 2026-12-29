package testdb

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/config"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/database"
)

const (
	cleanupTimeout     = 30 * time.Second
	maximumConnections = 4
)

type Database struct {
	Name  string
	Pool  *pgxpool.Pool
	Admin *pgxpool.Pool
}

func New(t *testing.T) Database {
	t.Helper()
	settings, err := config.LoadMigrate(os.LookupEnv)
	if err != nil {
		t.Fatalf("integration tests need a real Postgres, use make up and make test: %v", err)
	}
	admin := open(t, settings.Postgres, 1)

	name := "marketlab_test_" + strings.ToLower(rand.Text())
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(t.Context(), "CREATE DATABASE "+quoted); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP DATABASE "+quoted+" WITH (FORCE)"); err != nil {
			t.Errorf("drop test database: %v", err)
		}
	})

	if _, err := admin.Exec(t.Context(), "ALTER DATABASE "+quoted+" SET synchronous_commit = off"); err != nil {
		t.Fatalf("configure test database: %v", err)
	}

	settings.Postgres.Database = name
	return Database{Name: name, Pool: open(t, settings.Postgres, maximumConnections), Admin: admin}
}

func open(t *testing.T, settings config.Postgres, connections int32) *pgxpool.Pool {
	t.Helper()
	pool, err := database.OpenPostgres(t.Context(), settings, func(c *pgxpool.Config) { c.MaxConns = connections })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}
