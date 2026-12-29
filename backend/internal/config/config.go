package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
)

const (
	Development = "development"
	Production  = "production"

	minimumPasswordLength  = 16
	minimumJWTSecretLength = 32
)

type Lookup func(name string) (string, bool)

type Runtime struct {
	Environment string
	LogLevel    slog.Level
}

type Postgres struct {
	Host     string
	Port     int
	Database string
	User     string
	Password Secret
	SSLMode  string
}

type Redis struct {
	Host string
	Port int
}

type API struct {
	Runtime   Runtime
	HTTPPort  int
	Postgres  Postgres
	Redis     Redis
	JWTSecret Secret
}

type Migrate struct {
	Runtime  Runtime
	Postgres Postgres
}

func (r Redis) Address() string {
	return net.JoinHostPort(r.Host, strconv.Itoa(r.Port))
}

func LoadAPI(lookup Lookup) (API, error) {
	r := reader{lookup: lookup}
	loaded := API{
		Runtime:   r.runtime(),
		HTTPPort:  r.port("HTTP_PORT"),
		Postgres:  r.postgres(),
		Redis:     Redis{Host: r.required("REDIS_HOST"), Port: r.port("REDIS_PORT")},
		JWTSecret: r.secret("JWT_SECRET", minimumJWTSecretLength),
	}
	if err := r.err(); err != nil {
		return API{}, err
	}
	return loaded, nil
}

func LoadMigrate(lookup Lookup) (Migrate, error) {
	r := reader{lookup: lookup}
	loaded := Migrate{Runtime: r.runtime(), Postgres: r.postgres()}
	if err := r.err(); err != nil {
		return Migrate{}, err
	}
	return loaded, nil
}

type reader struct {
	lookup   Lookup
	problems []error
}

func (r *reader) err() error {
	if len(r.problems) == 0 {
		return nil
	}
	return fmt.Errorf("invalid configuration: %w", errors.Join(r.problems...))
}

func (r *reader) reject(name, problem string) {
	r.problems = append(r.problems, fmt.Errorf("%s %s", name, problem))
}

func (r *reader) required(name string) string {
	value, _ := r.lookup(name)
	value = strings.TrimSpace(value)
	if value == "" {
		r.reject(name, "is required")
	}
	return value
}

func (r *reader) choice(name string, allowed ...string) string {
	value := r.required(name)
	if value != "" && !slices.Contains(allowed, value) {
		r.reject(name, "must be one of "+strings.Join(allowed, ", "))
	}
	return value
}

func (r *reader) port(name string) int {
	value := r.required(name)
	if value == "" {
		return 0
	}
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		r.reject(name, "must be a port between 1 and 65535")
		return 0
	}
	return port
}

func (r *reader) secret(name string, minimumLength int) Secret {
	value := r.required(name)
	if value != "" && len(value) < minimumLength {
		r.reject(name, fmt.Sprintf("must be at least %d characters", minimumLength))
	}
	return Secret(value)
}

func (r *reader) runtime() Runtime {
	environment := r.choice("APP_ENV", Development, Production)
	name := r.choice("LOG_LEVEL", "debug", "info", "warn", "error")
	levels := map[string]slog.Level{
		"debug": slog.LevelDebug,
		"info":  slog.LevelInfo,
		"warn":  slog.LevelWarn,
		"error": slog.LevelError,
	}
	return Runtime{Environment: environment, LogLevel: levels[name]}
}

func (r *reader) postgres() Postgres {
	return Postgres{
		Host:     r.required("POSTGRES_HOST"),
		Port:     r.port("POSTGRES_PORT"),
		Database: r.required("POSTGRES_DB"),
		User:     r.required("POSTGRES_USER"),
		Password: r.secret("POSTGRES_PASSWORD", minimumPasswordLength),
		SSLMode:  r.choice("POSTGRES_SSLMODE", "disable", "require", "verify-ca", "verify-full"),
	}
}
