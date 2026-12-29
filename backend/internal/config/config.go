package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

const (
	Development = "development"
	Production  = "production"

	shortestDuration = 40 * time.Millisecond
	longestDuration  = time.Hour

	minimumPasswordLength  = 16
	minimumJWTSecretLength = 32
)

var maximumCapital = decimal.New(1, 12)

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
	Runtime            Runtime
	HTTPPort           int
	Postgres           Postgres
	Redis              Redis
	JWTSecret          Secret
	AllowedOrigins     []string
	InitialCapital     decimal.Decimal
	AuthLimitPerMinute int
	UserLimitPerMinute int
}

type Migrate struct {
	Runtime    Runtime
	Postgres   Postgres
	MarketSeed uint32
}

type Worker struct {
	Runtime         Runtime
	Postgres        Postgres
	SimulatedMinute time.Duration
	ClosedPeriod    time.Duration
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

		AllowedOrigins:     r.origins("CORS_ALLOWED_ORIGINS"),
		InitialCapital:     r.amount("INITIAL_CAPITAL"),
		AuthLimitPerMinute: r.positive("AUTH_LIMIT_PER_MINUTE"),
		UserLimitPerMinute: r.positive("USER_LIMIT_PER_MINUTE"),
	}
	if err := r.err(); err != nil {
		return API{}, err
	}
	return loaded, nil
}

func LoadMigrate(lookup Lookup) (Migrate, error) {
	r := reader{lookup: lookup}
	loaded := Migrate{Runtime: r.runtime(), Postgres: r.postgres(), MarketSeed: r.seed("MARKET_SEED")}
	if err := r.err(); err != nil {
		return Migrate{}, err
	}
	return loaded, nil
}

func LoadWorker(lookup Lookup) (Worker, error) {
	r := reader{lookup: lookup}
	loaded := Worker{
		Runtime:         r.runtime(),
		Postgres:        r.postgres(),
		SimulatedMinute: r.duration("SIMULATED_MINUTE"),
		ClosedPeriod:    r.duration("CLOSED_PERIOD"),
	}
	if err := r.err(); err != nil {
		return Worker{}, err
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

func (r *reader) positive(name string) int {
	value := r.required(name)
	if value == "" {
		return 0
	}
	number, err := strconv.Atoi(value)
	if err != nil || number < 1 {
		r.reject(name, "must be a whole number above zero")
		return 0
	}
	return number
}

func (r *reader) duration(name string) time.Duration {
	value := r.required(name)
	if value == "" {
		return 0
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration < shortestDuration || duration > longestDuration {
		r.reject(name, "must be a duration between 40ms and 1h, such as 4s")
		return 0
	}
	return duration
}

func (r *reader) seed(name string) uint32 {
	value := r.required(name)
	if value == "" {
		return 0
	}
	seed, err := strconv.ParseUint(value, 10, 32)
	if err != nil {
		r.reject(name, "must be a whole number between 0 and 4294967295")
		return 0
	}
	return uint32(seed)
}

func (r *reader) amount(name string) decimal.Decimal {
	value := r.required(name)
	if value == "" {
		return decimal.Zero
	}
	amount, err := decimal.NewFromString(value)
	if err != nil || !amount.IsPositive() || !amount.Equal(amount.Truncate(2)) || amount.GreaterThan(maximumCapital) {
		r.reject(name, "must be a positive amount with at most two decimals")
		return decimal.Zero
	}
	return amount
}

func (r *reader) origins(name string) []string {
	value := r.required(name)
	if value == "" {
		return nil
	}
	origins := strings.Split(value, ",")
	for i, origin := range origins {
		origins[i] = strings.TrimSpace(origin)
		parsed, err := url.Parse(origins[i])
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" ||
			origins[i] != parsed.Scheme+"://"+parsed.Host {
			r.reject(name, "must be a comma-separated list of origins such as http://localhost:5173")
			return nil
		}
	}
	return origins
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
