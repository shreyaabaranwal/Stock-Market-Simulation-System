package middleware

import (
	"math"
	"net/http"
	"net/netip"
	"slices"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/apperr"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/httpx"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/ratelimit"
)

const ipv6NetworkBits = 64

func LimitRate(limiter ratelimit.Limiter, rule ratelimit.Rule, key func(*gin.Context) string) gin.HandlerFunc {
	return func(c *gin.Context) {
		decision, err := limiter.Allow(c.Request.Context(), rule, key(c))
		if err != nil {
			httpx.WriteError(c, err)
			return
		}
		if !decision.Allowed {
			c.Header("Retry-After", strconv.Itoa(max(1, int(math.Ceil(decision.RetryAfter.Seconds())))))
			httpx.WriteError(c, apperr.RateLimited())
			return
		}
		c.Next()
	}
}

func ClientNetwork(c *gin.Context) string {
	address, err := netip.ParseAddr(c.ClientIP())
	if err != nil {
		return "unknown"
	}
	address = address.Unmap().WithZone("")
	if address.Is4() {
		return address.String()
	}
	network, err := address.Prefix(ipv6NetworkBits)
	if err != nil {
		return "unknown"
	}
	return network.String()
}

func LimitBody(maximumBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maximumBytes)
		c.Next()
	}
}

func AllowOrigins(allowed []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Writer.Header().Add("Vary", "Origin")
		origin := c.GetHeader("Origin")
		permitted := origin != "" && slices.Contains(allowed, origin)
		if permitted {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Access-Control-Expose-Headers", RequestIDHeader+", Retry-After")
		}
		if c.Request.Method == http.MethodOptions && c.GetHeader("Access-Control-Request-Method") != "" {
			if permitted {
				c.Header("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE")
				c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type")
				c.Header("Access-Control-Max-Age", "600")
			}
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func RefuseOtherOrigins(allowed []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if origin := c.GetHeader("Origin"); origin != "" && !slices.Contains(allowed, origin) {
			httpx.WriteError(c, apperr.OriginNotAllowed())
			return
		}
		c.Next()
	}
}

func SecureResponses(c *gin.Context) {
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "no-store")
	c.Next()
}
