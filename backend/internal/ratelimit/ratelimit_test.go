package ratelimit

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var rule = Rule{Name: "test", Limit: 3, Window: time.Minute}

func allow(t *testing.T, limiter Limiter, key string) Decision {
	t.Helper()
	decision, err := limiter.Allow(t.Context(), rule, key)
	if err != nil {
		t.Fatal(err)
	}
	return decision
}

func TestLocalLimitsEachKeyPerWindow(t *testing.T) {
	t.Parallel()
	now := time.Unix(1000, 0)
	limiter := NewLocal(func() time.Time { return now })
	for range rule.Limit {
		if !allow(t, limiter, "a").Allowed {
			t.Fatal("refused below the limit")
		}
	}
	now = now.Add(20 * time.Second)
	if decision := allow(t, limiter, "a"); decision.Allowed || decision.RetryAfter != 40*time.Second {
		t.Fatalf("decision = %+v", decision)
	}
	if !allow(t, limiter, "b").Allowed {
		t.Fatal("one key affected another")
	}
	now = now.Add(40 * time.Second)
	if !allow(t, limiter, "a").Allowed {
		t.Fatal("still refused in a new window")
	}
}

func TestLocalRefusesNewKeysWhenFullAndRecovers(t *testing.T) {
	t.Parallel()
	now := time.Unix(1000, 0)
	limiter := NewLocal(func() time.Time { return now })
	for i := range maximumLocalKeys {
		allow(t, limiter, strconv.Itoa(i))
	}
	if allow(t, limiter, "extra").Allowed {
		t.Fatal("memory is not bounded")
	}
	now = now.Add(rule.Window)
	if !allow(t, limiter, "extra").Allowed {
		t.Fatal("expired keys were not discarded")
	}
}

func TestLocalIsExactUnderConcurrency(t *testing.T) {
	t.Parallel()
	limiter := NewLocal(time.Now)
	var allowed atomic.Int64
	var group sync.WaitGroup
	for range 100 {
		group.Go(func() {
			if decision, err := limiter.Allow(t.Context(), rule, "a"); err == nil && decision.Allowed {
				allowed.Add(1)
			}
		})
	}
	group.Wait()
	if allowed.Load() != int64(rule.Limit) {
		t.Fatalf("allowed %d", allowed.Load())
	}
}

type unreliable struct {
	broken bool
	calls  int
}

func (u *unreliable) Allow(context.Context, Rule, string) (Decision, error) {
	u.calls++
	if u.broken {
		return Decision{}, errors.New("connection refused")
	}
	return Decision{Allowed: true}, nil
}

func TestFallbackKeepsLimitingAndReturnsToThePrimary(t *testing.T) {
	t.Parallel()
	now := time.Unix(1000, 0)
	primary := &unreliable{broken: true}
	limiter := NewWithFallback(primary, slog.New(slog.DiscardHandler), func() time.Time { return now })
	for i := range 10 {
		if allowed := allow(t, limiter, "a").Allowed; allowed != (i < rule.Limit) {
			t.Fatalf("request %d: allowed = %v", i, allowed)
		}
	}
	if primary.calls != 1 {
		t.Fatalf("asked the broken limiter %d times", primary.calls)
	}
	primary.broken = false
	now = now.Add(redisRetryAfter)
	if !allow(t, limiter, "a").Allowed || primary.calls != 2 {
		t.Fatal("did not return to the primary limiter")
	}
}
