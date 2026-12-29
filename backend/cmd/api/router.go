package main

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/apperr"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/httpx"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/middleware"
)

const readinessTimeout = 2 * time.Second

func newRouter(logger *slog.Logger, dependencies ...httpx.Dependency) (*gin.Engine, error) {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.HandleMethodNotAllowed = true
	if err := router.SetTrustedProxies(nil); err != nil {
		return nil, fmt.Errorf("set trusted proxies: %w", err)
	}
	router.Use(middleware.RequestID(), middleware.LogRequests(logger), middleware.Recover(logger))
	router.NoRoute(func(c *gin.Context) { httpx.WriteError(c, apperr.NotFound("This address does not exist.")) })
	router.NoMethod(func(c *gin.Context) { httpx.WriteError(c, apperr.MethodNotAllowed()) })

	router.GET("/healthz", httpx.Live)
	router.GET("/readyz", httpx.Ready(logger, readinessTimeout, dependencies...))
	return router, nil
}
