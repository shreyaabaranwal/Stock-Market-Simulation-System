package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

const (
	testPassword = "test-postgres-password"
	testJWT      = "test-jwt-secret-with-enough-characters"
)

func validEnvironment() map[string]string {
	return map[string]string{
		"APP_ENV":           "development",
		"LOG_LEVEL":         "warn",
		"HTTP_PORT":         "8080",
		"POSTGRES_HOST":     "localhost",
		"POSTGRES_PORT":     "5433",
		"POSTGRES_DB":       "marketlab",
		"POSTGRES_USER":     "marketlab",
		"POSTGRES_PASSWORD": testPassword,
		"POSTGRES_SSLMODE":  "disable",
		"REDIS_HOST":        "localhost",
		"REDIS_PORT":        "6379",
		"JWT_SECRET":        testJWT,

		"CORS_ALLOWED_ORIGINS":  "http://localhost:5173, https://marketlab.example",
		"INITIAL_CAPITAL":       "1000000.00",
		"AUTH_LIMIT_PER_MINUTE": "20",
		"USER_LIMIT_PER_MINUTE": "600",
		"MARKET_SEED":           "42",
		"SIMULATED_MINUTE":      "4s",
		"CLOSED_PERIOD":         "20s",
	}
}

func lookupIn(values map[string]string) Lookup {
	return func(name string) (string, bool) {
		value, found := values[name]
		return value, found
	}
}

func TestLoadAPIReadsEveryValue(t *testing.T) {
	t.Parallel()
	got, err := LoadAPI(lookupIn(validEnvironment()))
	if err != nil {
		t.Fatal(err)
	}
	want := API{
		Runtime:  Runtime{Environment: Development, LogLevel: slog.LevelWarn},
		HTTPPort: 8080,
		Postgres: Postgres{
			Host: "localhost", Port: 5433, Database: "marketlab",
			User: "marketlab", Password: testPassword, SSLMode: "disable",
		},
		Redis:     Redis{Host: "localhost", Port: 6379},
		JWTSecret: testJWT,

		AllowedOrigins:     []string{"http://localhost:5173", "https://marketlab.example"},
		InitialCapital:     decimal.RequireFromString("1000000.00"),
		AuthLimitPerMinute: 20,
		UserLimitPerMinute: 600,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatal("loaded configuration differs from the environment")
	}
	if address := got.Redis.Address(); address != "localhost:6379" {
		t.Fatalf("redis address = %q", address)
	}
}

func loadEverything(lookup Lookup) error {
	_, apiErr := LoadAPI(lookup)
	_, workerErr := LoadWorker(lookup)
	_, migrateErr := LoadMigrate(lookup)
	return errors.Join(apiErr, workerErr, migrateErr)
}

func TestEveryVariableIsRequired(t *testing.T) {
	t.Parallel()
	for name := range validEnvironment() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			values := validEnvironment()
			delete(values, name)
			err := loadEverything(lookupIn(values))
			if err == nil || !strings.Contains(err.Error(), name+" is required") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestInvalidValuesAreRejectedWithoutRepeatingThem(t *testing.T) {
	t.Parallel()
	invalid := map[string]string{
		"APP_ENV":           "staging-typo",
		"LOG_LEVEL":         "loud",
		"HTTP_PORT":         "70000",
		"POSTGRES_PORT":     "0",
		"REDIS_PORT":        "sixthousand",
		"POSTGRES_PASSWORD": "shortpass",
		"POSTGRES_SSLMODE":  "prefer",
		"JWT_SECRET":        "tooshortsecret",

		"CORS_ALLOWED_ORIGINS":  "http://localhost:5173/path",
		"INITIAL_CAPITAL":       "100.005",
		"AUTH_LIMIT_PER_MINUTE": "-3",
		"USER_LIMIT_PER_MINUTE": "many",
		"MARKET_SEED":           "-1",
		"SIMULATED_MINUTE":      "1ms",
		"CLOSED_PERIOD":         "soon",
	}
	for name, value := range invalid {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			values := validEnvironment()
			values[name] = value
			err := loadEverything(lookupIn(values))
			if err == nil || !strings.Contains(err.Error(), name+" must be") {
				t.Fatalf("error = %v", err)
			}
			if strings.Contains(err.Error(), value) {
				t.Fatalf("error repeats the rejected value: %v", err)
			}
		})
	}
}

func TestLoadAPIReportsAllProblemsTogether(t *testing.T) {
	t.Parallel()
	values := validEnvironment()
	delete(values, "JWT_SECRET")
	delete(values, "POSTGRES_HOST")
	_, err := LoadAPI(lookupIn(values))
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, name := range []string{"JWT_SECRET", "POSTGRES_HOST"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error omits %s: %v", name, err)
		}
	}
}

func TestLoadMigrateNeedsOnlyDatabaseSettings(t *testing.T) {
	t.Parallel()
	values := validEnvironment()
	maps.DeleteFunc(values, func(name, _ string) bool {
		return name == "JWT_SECRET" || name == "HTTP_PORT" || strings.HasPrefix(name, "REDIS_")
	})
	if _, err := LoadMigrate(lookupIn(values)); err != nil {
		t.Fatal(err)
	}
}

func TestSecretsNeverAppearInOutput(t *testing.T) {
	t.Parallel()
	loaded, err := LoadAPI(lookupIn(validEnvironment()))
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(loaded)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	for _, environment := range []string{Development, Production} {
		logger := Runtime{Environment: environment}.NewLogger(&logs)
		logger.Info("loaded", "config", loaded, "secret", loaded.JWTSecret)
	}
	output := fmt.Sprintf("%v %+v %#v %s %s", loaded, loaded, loaded, encoded, logs.String())
	for _, secret := range []string{testPassword, testJWT} {
		if strings.Contains(output, secret) {
			t.Fatal("a secret was printed")
		}
	}
}

func TestLoggerFormatAndLevel(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	logger := Runtime{Environment: Production, LogLevel: slog.LevelWarn}.NewLogger(&logs)
	logger.Info("hidden")
	logger.Warn("shown")
	var entry map[string]any
	if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
		t.Fatalf("expected one JSON line, got %q: %v", logs.String(), err)
	}
	if entry["msg"] != "shown" {
		t.Fatalf("message = %v", entry["msg"])
	}
}
