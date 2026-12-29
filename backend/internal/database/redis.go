package database

import (
	"context"

	"github.com/redis/go-redis/v9"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/config"
)

func OpenRedis(settings config.Redis) *redis.Client {
	return redis.NewClient(&redis.Options{Addr: settings.Address(), ContextTimeoutEnabled: true})
}

func PingRedis(client *redis.Client) func(context.Context) error {
	return func(ctx context.Context) error {
		return client.Ping(ctx).Err()
	}
}
