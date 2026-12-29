package tests

import (
	"crypto/rand"
	"net"
	"os"
	"testing"
	"time"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/config"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/database"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/ratelimit"
)

func redisLimiter(t *testing.T, change func(*config.Redis)) *ratelimit.Redis {
	t.Helper()
	settings, err := config.LoadAPI(os.LookupEnv)
	if err != nil {
		t.Fatal(err)
	}
	change(&settings.Redis)
	client := database.OpenRedis(settings.Redis)
	t.Cleanup(func() { _ = client.Close() })
	return ratelimit.NewRedis(client)
}

func TestRedisLimitIsSharedAndExpires(t *testing.T) {
	t.Parallel()
	same := func(*config.Redis) {}
	limiters := []*ratelimit.Redis{redisLimiter(t, same), redisLimiter(t, same)}
	rule := ratelimit.Rule{Name: "shared", Limit: 4, Window: 500 * time.Millisecond}
	key := rand.Text()
	for i := range 6 {
		decision, err := limiters[i%2].Allow(t.Context(), rule, key)
		if err != nil {
			t.Fatal(err)
		}
		if decision.Allowed != (i < rule.Limit) || decision.RetryAfter <= 0 || decision.RetryAfter > rule.Window {
			t.Fatalf("request %d: decision = %+v", i, decision)
		}
	}
	time.Sleep(rule.Window + 50*time.Millisecond)
	if decision, err := limiters[0].Allow(t.Context(), rule, key); err != nil || !decision.Allowed {
		t.Fatalf("decision = %+v, error = %v", decision, err)
	}
}

func TestAHungRedisDoesNotStallRequests(t *testing.T) {
	t.Parallel()
	var listenConfig net.ListenConfig
	listener, err := listenConfig.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	address, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatal("unexpected address type")
	}
	hung := redisLimiter(t, func(r *config.Redis) { r.Host, r.Port = "127.0.0.1", address.Port })
	limiter := ratelimit.NewWithFallback(hung, silent, time.Now)
	started := time.Now()
	for i := range 5 {
		decision, err := limiter.Allow(t.Context(), ratelimit.Rule{Name: "hung", Limit: 3, Window: time.Minute}, "a")
		if err != nil || decision.Allowed != (i < 3) {
			t.Fatalf("request %d: decision = %+v, error = %v", i, decision, err)
		}
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("took %s", elapsed)
	}
}
