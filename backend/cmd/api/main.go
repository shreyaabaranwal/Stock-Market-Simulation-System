package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/config"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/database"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/httpx"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/server"
)

const shutdownGrace = 10 * time.Second

func main() {
	if err := run(); err != nil {
		slog.Error("api failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	settings, err := config.LoadAPI(os.LookupEnv)
	if err != nil {
		return err
	}
	logger := settings.Runtime.NewLogger(os.Stdout)

	pool, err := database.OpenPostgres(ctx, settings.Postgres)
	if err != nil {
		return err
	}
	defer pool.Close()

	redisClient := database.OpenRedis(settings.Redis)
	defer func() { _ = redisClient.Close() }()

	router, err := server.New(server.Dependencies{
		Settings: settings, Logger: logger, Pool: pool, Redis: redisClient, Now: time.Now,
	})
	if err != nil {
		return err
	}

	var listenConfig net.ListenConfig
	listener, err := listenConfig.Listen(ctx, "tcp", ":"+strconv.Itoa(settings.HTTPPort))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	logger.InfoContext(ctx, "api started", "address", listener.Addr().String())

	err = httpx.Serve(ctx, httpx.NewServer(router, logger), listener, shutdownGrace)
	logger.InfoContext(ctx, "api stopped")
	return err
}
