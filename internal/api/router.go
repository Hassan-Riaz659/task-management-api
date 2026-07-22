// Package api wires HTTP routes to handlers and middleware. Keeping route
// registration in its own package (rather than inline in cmd/api/main.go)
// keeps main.go focused purely on dependency construction/wiring, and
// makes the full route table readable in one place.
package api

import (
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/hassanterhana/task-management-api/internal/auth"
	"github.com/hassanterhana/task-management-api/internal/docs"
	"github.com/hassanterhana/task-management-api/internal/handlers"
	"github.com/hassanterhana/task-management-api/internal/middleware"
)

// Dependencies bundles everything the router needs to register routes.
// Passing a single struct keeps NewRouter's signature stable as more
// handlers/middleware are added over time.
type Dependencies struct {
	Logger         *zap.Logger
	TokenManager   auth.TokenManager
	AllowedOrigins []string
	TrustedProxies []string
	RequestTimeout time.Duration

	// GlobalRateLimiter applies to every /api/v1 route; AuthRateLimiter
	// applies additionally (and more strictly) to just /register and
	// /login, since those are the routes a credential-stuffing/brute-force
	// script would actually target.
	GlobalRateLimiter *middleware.IPRateLimiter
	AuthRateLimiter   *middleware.IPRateLimiter

	AuthHandler   *handlers.AuthHandler
	TaskHandler   *handlers.TaskHandler
	HealthHandler *handlers.HealthHandler
}

// NewRouter builds the fully configured Gin engine: global middleware,
// public routes, and JWT-protected routes.
func NewRouter(deps Dependencies) *gin.Engine {
	router := gin.New()

	// SetTrustedProxies controls which peers Gin will believe when they
	// set X-Forwarded-For/X-Real-IP (used by c.ClientIP(), which the rate
	// limiter relies on). Passing nil/empty here — the default when
	// SERVER_TRUSTED_PROXIES is unset — makes Gin trust NO proxy and fall
	// back to the raw connection's remote address, which is the safe
	// default: without an explicit, correct proxy list, blindly trusting
	// X-Forwarded-For would let any client set that header to an
	// arbitrary value and rate-limit as someone else entirely.
	if err := router.SetTrustedProxies(deps.TrustedProxies); err != nil {
		deps.Logger.Warn("invalid SERVER_TRUSTED_PROXIES value, falling back to trusting no proxies", zap.Error(err))
		_ = router.SetTrustedProxies(nil)
	}

	// Global middleware, applied to every request in this order:
	// recovery must wrap everything so a panic anywhere is still caught
	// and logged; request logging comes next so every request (even ones
	// that fail auth) is recorded; security headers and CORS run before
	// routing so they apply even to preflight OPTIONS requests; the
	// per-request timeout wraps everything after it so a slow downstream
	// call in any handler is bounded.
	router.Use(middleware.Recovery(deps.Logger))
	router.Use(middleware.RequestLogger(deps.Logger))
	router.Use(middleware.SecurityHeaders())
	router.Use(middleware.CORS(deps.AllowedOrigins))
	// A zero/negative RequestTimeout (e.g. Dependencies built without
	// setting it explicitly, as in some tests) means "no request timeout
	// configured" — NOT "timeout instantly". context.WithTimeout(ctx, 0)
	// would produce an already-expired deadline and fail every single
	// request, so that case deliberately skips the middleware entirely
	// rather than wiring in a footgun default.
	if deps.RequestTimeout > 0 {
		router.Use(middleware.Timeout(deps.RequestTimeout))
	}
	if deps.GlobalRateLimiter != nil {
		router.Use(deps.GlobalRateLimiter.Middleware())
	}

	router.GET("/health/live", deps.HealthHandler.Live)
	router.GET("/health/ready", deps.HealthHandler.Ready)

	// Interactive Swagger/OpenAPI documentation — both handlers serve
	// content embedded into the binary at compile time (see
	// internal/docs), so this works identically whether the app is run
	// with `go run`, as a standalone binary, or inside the Docker image.
	router.GET("/docs", docs.ServeUI)
	router.GET("/docs/openapi.yaml", docs.ServeSpec)

	v1 := router.Group("/api/v1")
	{
		// Public routes — no authentication required, but still behind
		// their own stricter rate limit given they're the most
		// attractive target for automated credential attacks.
		authRoutes := v1.Group("")
		if deps.AuthRateLimiter != nil {
			authRoutes.Use(deps.AuthRateLimiter.Middleware())
		}
		authRoutes.POST("/register", deps.AuthHandler.Register)
		authRoutes.POST("/login", deps.AuthHandler.Login)

		// Protected routes — every request must carry a valid JWT.
		tasks := v1.Group("/tasks")
		tasks.Use(middleware.RequireAuth(deps.TokenManager))
		{
			tasks.POST("", deps.TaskHandler.Create)
			tasks.GET("", deps.TaskHandler.List)
			tasks.GET("/:id", deps.TaskHandler.GetByID)
			// PATCH, not PUT: partial update semantics. See the doc
			// comment on TaskHandler.Update for the REST rationale.
			tasks.PATCH("/:id", deps.TaskHandler.Update)
			tasks.DELETE("/:id", deps.TaskHandler.Delete)
		}
	}

	return router
}
