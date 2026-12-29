package ratelimit

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	redisTimeout     = 250 * time.Millisecond
	redisRetryAfter  = 5 * time.Second
	maximumLocalKeys = 100_000
)

type Rule struct {
	Name   string
	Limit  int
	Window time.Duration
}

type Decision struct {
	Allowed    bool
	RetryAfter time.Duration
}

type Limiter interface {
	Allow(ctx context.Context, rule Rule, key string) (Decision, error)
}

var countScript = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 then
  redis.call('PEXPIRE', KEYS[1], ARGV[1])
end
return {count, redis.call('PTTL', KEYS[1])}
`)

type Redis struct {
	client *redis.Client
}

func NewRedis(client *redis.Client) *Redis {
	return &Redis{client: client}
}

func (r *Redis) Allow(ctx context.Context, rule Rule, key string) (Decision, error) {
	result, err := countScript.Run(ctx, r.client,
		[]string{"ratelimit:" + rule.Name + ":" + key}, rule.Window.Milliseconds()).Int64Slice()
	if err != nil {
		return Decision{}, err
	}
	return Decision{
		Allowed:    result[0] <= int64(rule.Limit),
		RetryAfter: time.Duration(result[1]) * time.Millisecond,
	}, nil
}

type window struct {
	count  int
	endsAt time.Time
}

type Local struct {
	now     func() time.Time
	mutex   sync.Mutex
	windows map[string]window
}

func NewLocal(now func() time.Time) *Local {
	return &Local{now: now, windows: map[string]window{}}
}

func (l *Local) Allow(_ context.Context, rule Rule, key string) (Decision, error) {
	l.mutex.Lock()
	defer l.mutex.Unlock()

	now := l.now()
	name := rule.Name + ":" + key
	current, found := l.windows[name]
	if found && !now.Before(current.endsAt) {
		found = false
	}
	if !found {
		if len(l.windows) >= maximumLocalKeys {
			l.discardExpired(now)
		}
		if len(l.windows) >= maximumLocalKeys {
			return Decision{RetryAfter: rule.Window}, nil
		}
		current = window{endsAt: now.Add(rule.Window)}
	}
	current.count++
	l.windows[name] = current
	return Decision{Allowed: current.count <= rule.Limit, RetryAfter: current.endsAt.Sub(now)}, nil
}

func (l *Local) discardExpired(now time.Time) {
	for name, current := range l.windows {
		if !now.Before(current.endsAt) {
			delete(l.windows, name)
		}
	}
}

type WithFallback struct {
	primary    Limiter
	fallback   *Local
	logger     *slog.Logger
	now        func() time.Time
	retryAfter atomic.Int64
}

func NewWithFallback(primary Limiter, logger *slog.Logger, now func() time.Time) *WithFallback {
	return &WithFallback{primary: primary, fallback: NewLocal(now), logger: logger, now: now}
}

func (f *WithFallback) Allow(ctx context.Context, rule Rule, key string) (Decision, error) {
	if f.now().UnixNano() < f.retryAfter.Load() {
		return f.fallback.Allow(ctx, rule, key)
	}
	limited, cancel := context.WithTimeout(ctx, redisTimeout)
	defer cancel()
	decision, err := f.primary.Allow(limited, rule, key)
	if err == nil {
		return decision, nil
	}
	if ctx.Err() == nil {
		f.retryAfter.Store(f.now().Add(redisRetryAfter).UnixNano())
		f.logger.WarnContext(ctx, "shared rate limiter unavailable, using the local limiter", "error", err)
	}
	return f.fallback.Allow(ctx, rule, key)
}
