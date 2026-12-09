// Package httpserver собирает HTTP-маршруты и middleware приложения.
package httpserver

import (
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
)

// Options содержит зависимости HTTP-сервера.
type Options struct {
	Env              string
	Logger           *slog.Logger
	MaxBodyBytes     int64
	RouteBodyLimits  map[string]int64
	RouteWriteLimits map[string]time.Duration
	Pinger           Pinger
	MigrationChecker ReadinessChecker
	CSRF             gin.HandlerFunc
	Metrics          gin.HandlerFunc
	Routes           func(*gin.Engine)
}

// NewRouter создаёт Gin-роутер с обязательным набором middleware.
func NewRouter(opts Options) *gin.Engine {
	router := gin.New()
	router.Use(RequestID())
	if opts.Metrics != nil {
		router.Use(opts.Metrics)
	}
	router.Use(
		Recovery(opts.Logger),
		RequestLogger(opts.Logger),
		SecurityHeaders(opts.Env),
		BodyLimit(opts.MaxBodyBytes, opts.RouteBodyLimits),
		WriteDeadline(opts.RouteWriteLimits, opts.Logger),
	)
	if opts.CSRF != nil {
		router.Use(opts.CSRF)
	}

	router.GET("/healthz", HealthHandler())
	router.GET("/readyz", ReadyHandler(opts.Pinger, opts.MigrationChecker))

	if opts.Routes != nil {
		opts.Routes(router)
	}

	return router
}
