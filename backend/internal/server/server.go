package server

import (
	"fmt"
	"log/slog"
	"runtime"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/apperr"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/auth"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/config"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/database"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/httpx"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/market"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/middleware"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/orders"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/ratelimit"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/users"
)

const (
	readinessTimeout = 2 * time.Second
	maximumBodyBytes = 64 << 10
)

type Dependencies struct {
	Settings config.API
	Logger   *slog.Logger
	Pool     *pgxpool.Pool
	Redis    *redis.Client
	Now      func() time.Time
}

func New(d Dependencies) (*gin.Engine, error) {
	hasher, err := auth.NewPasswordHasher(runtime.GOMAXPROCS(0))
	if err != nil {
		return nil, err
	}
	accessTokens := auth.NewAccessTokens(d.Settings.JWTSecret, d.Now)
	authentication := auth.NewHandler(
		auth.NewService(d.Pool, hasher, accessTokens, d.Settings.InitialCapital, d.Now),
		d.Settings.Runtime.Environment == config.Production, d.Now)
	profile := users.NewHandler(d.Pool)
	limiter := ratelimit.NewWithFallback(ratelimit.NewRedis(d.Redis), d.Logger, d.Now)

	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.HandleMethodNotAllowed = true
	if err := router.SetTrustedProxies(nil); err != nil {
		return nil, fmt.Errorf("set trusted proxies: %w", err)
	}
	router.Use(
		middleware.RequestID(),
		middleware.LogRequests(d.Logger),
		middleware.Recover(d.Logger),
		middleware.SecureResponses,
		middleware.AllowOrigins(d.Settings.AllowedOrigins),
		middleware.LimitBody(maximumBodyBytes),
	)
	router.NoRoute(func(c *gin.Context) { httpx.WriteError(c, apperr.NotFound("This address does not exist.")) })
	router.NoMethod(func(c *gin.Context) { httpx.WriteError(c, apperr.MethodNotAllowed()) })

	router.GET("/healthz", httpx.Live)
	router.GET("/readyz", httpx.Ready(d.Logger, readinessTimeout,
		httpx.Dependency{Name: "postgres", Required: true, Ping: d.Pool.Ping},
		httpx.Dependency{Name: "redis", Ping: database.PingRedis(d.Redis)}))

	api := router.Group("/api/v1")

	public := api.Group("/auth", middleware.RefuseOtherOrigins(d.Settings.AllowedOrigins), middleware.LimitRate(limiter,
		ratelimit.Rule{Name: "auth", Limit: d.Settings.AuthLimitPerMinute, Window: time.Minute},
		middleware.ClientNetwork))
	public.POST("/register", authentication.Register)
	public.POST("/login", authentication.Login)
	public.POST("/refresh", authentication.Refresh)
	public.POST("/logout", authentication.Logout)

	private := api.Group("", auth.RequireUser(accessTokens), middleware.LimitRate(limiter,
		ratelimit.Rule{Name: "user", Limit: d.Settings.UserLimitPerMinute, Window: time.Minute},
		auth.UserKey))
	private.GET("/users/me", profile.Me)
	private.PATCH("/users/me", profile.UpdateMe)
	market.NewHandler(market.NewReader(d.Pool)).Register(private)
	orders.NewHandler(orders.NewService(d.Pool)).Register(private)
	return router, nil
}
