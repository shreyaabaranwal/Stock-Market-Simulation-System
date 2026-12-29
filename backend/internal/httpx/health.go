package httpx

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/apperr"
)

const (
	statusUp   = "up"
	statusDown = "down"
)

type Dependency struct {
	Name     string
	Required bool
	Ping     func(ctx context.Context) error
}

type readiness struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks"`
}

func Live(c *gin.Context) {
	WriteData(c, http.StatusOK, gin.H{"status": "alive"})
}

func Ready(logger *slog.Logger, timeout time.Duration, dependencies ...Dependency) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
		defer cancel()

		failures := make([]error, len(dependencies))
		var group sync.WaitGroup
		for i, dependency := range dependencies {
			group.Go(func() { failures[i] = dependency.Ping(ctx) })
		}
		group.Wait()

		result := readiness{Status: "ready", Checks: make(map[string]string, len(dependencies))}
		blocked := false
		for i, dependency := range dependencies {
			if failures[i] == nil {
				result.Checks[dependency.Name] = statusUp
				continue
			}
			logger.WarnContext(ctx, "dependency unavailable",
				"dependency", dependency.Name, "required", dependency.Required, "error", failures[i])
			result.Checks[dependency.Name] = statusDown
			result.Status = "degraded"
			blocked = blocked || dependency.Required
		}
		if blocked {
			WriteError(c, apperr.NotReady(result.Checks))
			return
		}
		WriteData(c, http.StatusOK, result)
	}
}
