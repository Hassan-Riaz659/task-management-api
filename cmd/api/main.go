// Command api is the entry point of the Task Management API. Its only
// job is dependency construction and wiring — reading config, opening the
// database, building repositories -> services -> handlers, registering
// routes, and running the HTTP server with graceful shutdown. No business
// logic belongs here; if you find yourself adding an if-statement that
// isn't about wiring, it probably belongs in internal/service instead.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	gormlogger "gorm.io/gorm/logger"

	"github.com/hassanterhana/task-management-api/internal/api"
	"github.com/hassanterhana/task-management-api/internal/auth"
	"github.com/hassanterhana/task-management-api/internal/config"
	"github.com/hassanterhana/task-management-api/internal/database"
	"github.com/hassanterhana/task-management-api/internal/handlers"
	"github.com/hassanterhana/task-management-api/internal/middleware"
	"github.com/hassanterhana/task-management-api/internal/notifier"
	"github.com/hassanterhana/task-management-api/internal/repository"
	"github.com/hassanterhana/task-management-api/internal/service"
	"github.com/hassanterhana/task-management-api/pkg/logger"
)

func main() {
	// 1. Configuration — fail fast if anything required is missing.
	cfg, err := config.Load()
	if err != nil {
		// The structured logger isn't built yet (it depends on config),
		// so this one line uses the standard library directly.
		fmt.Fprintf(os.Stderr, "failed to load configuration: %v\n", err)
		os.Exit(1)
	}

	// 2. Logging. A single zap logger instance backs both the
	// pkg/logger.Logger abstraction (for anything written against that
	// interface) and the raw *zap.Logger needed by Gin middleware/GORM.
	appLogger := logger.New(cfg.Log.Env, cfg.Log.Level)
	defer func() { _ = appLogger.Sync() }()

	zapLogger := appLogger.Zap()
	zapLogger.Info("starting task-management-api",
		zap.String("env", cfg.App.Env),
		zap.String("port", cfg.Server.Port),
	)

	// 3. Database connection.
	gormLogLevel := gormlogger.Warn
	if cfg.App.Env != "production" {
		gormLogLevel = gormlogger.Info
	}
	db, err := database.Connect(cfg.Database, gormLogLevel)
	if err != nil {
		zapLogger.Fatal("failed to connect to database", zap.Error(err))
	}
	zapLogger.Info("database connection established")

	// AutoMigrate is convenient for local development / demos. In a real
	// production deployment, schema changes should be applied via the
	// versioned SQL files in migrations/ using a tool like
	// golang-migrate, run as a separate release step — not on every
	// process boot.
	if !cfg.IsProduction() {
		if err := database.AutoMigrate(db); err != nil {
			zapLogger.Fatal("failed to auto-migrate database", zap.Error(err))
		}
		zapLogger.Info("database auto-migration complete")
	}

	if cfg.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	}

	// 4. Background notification worker.
	//
	// GO CONCEPT — an application-lifetime context, distinct from any
	// request context: workerCtx exists for as long as the process is
	// running and is cancelled exactly once, during shutdown (step 8
	// below). It has nothing to do with any individual HTTP request's
	// context — that distinction is the whole reason internal/notifier
	// works correctly (see its doc comments for the goroutine-leak/wrong-
	// context bug this avoids).
	workerCtx, cancelWorkerCtx := context.WithCancel(context.Background())
	defer cancelWorkerCtx() // safety net if main returns some other way

	taskNotifier := notifier.NewTaskNotifier(zapLogger, cfg.Notifier.BufferSize, cfg.Notifier.EnqueueTimeout)

	// GO CONCEPT — starting a long-lived background worker goroutine:
	// this is the ONLY place Run() is ever called, and it happens exactly
	// once, for the entire lifetime of the process. It blocks inside its
	// own for-select loop (see internal/notifier/task_notifier.go) until
	// workerCtx is cancelled below during shutdown.
	go taskNotifier.Run(workerCtx)
	zapLogger.Info("background notification worker started",
		zap.Int("channel_buffer_size", cfg.Notifier.BufferSize),
	)

	// 4b. Rate limiters. Each gets its own background cleanup goroutine,
	// started under the same application-lifetime workerCtx as the task
	// notifier above and stopped the same way (cancelling workerCtx during
	// shutdown) — one consistent pattern for every long-lived background
	// goroutine in this process, rather than a bespoke shutdown mechanism
	// per feature.
	globalLimiter := middleware.NewIPRateLimiter(cfg.RateLimit.Global.RequestsPerSecond, cfg.RateLimit.Global.Burst)
	authLimiter := middleware.NewIPRateLimiter(cfg.RateLimit.Auth.RequestsPerSecond, cfg.RateLimit.Auth.Burst)
	go globalLimiter.CleanupLoop(workerCtx, 5*time.Minute, 10*time.Minute)
	go authLimiter.CleanupLoop(workerCtx, 5*time.Minute, 10*time.Minute)
	zapLogger.Info("rate limiters configured",
		zap.Float64("global_rps", cfg.RateLimit.Global.RequestsPerSecond),
		zap.Int("global_burst", cfg.RateLimit.Global.Burst),
		zap.Float64("auth_rps", cfg.RateLimit.Auth.RequestsPerSecond),
		zap.Int("auth_burst", cfg.RateLimit.Auth.Burst),
	)

	// 5. Dependency injection: repository -> service -> handler.
	tokenManager := auth.NewJWTManager(cfg.JWT.Secret, cfg.JWT.AccessTokenTTL, cfg.JWT.Issuer)

	userRepo := repository.NewUserRepository(db)
	taskRepo := repository.NewTaskRepository(db)

	authService := service.NewAuthService(userRepo, tokenManager, int64(cfg.JWT.AccessTokenTTL.Seconds()))
	taskService := service.NewTaskService(taskRepo, taskNotifier)

	authHandler := handlers.NewAuthHandler(authService)
	taskHandler := handlers.NewTaskHandler(taskService)
	healthHandler := handlers.NewHealthHandler(db)

	router := api.NewRouter(api.Dependencies{
		Logger:            zapLogger,
		TokenManager:      tokenManager,
		AllowedOrigins:    cfg.CORS.AllowedOrigins,
		TrustedProxies:    cfg.Server.TrustedProxies,
		RequestTimeout:    cfg.Server.RequestTimeout,
		GlobalRateLimiter: globalLimiter,
		AuthRateLimiter:   authLimiter,
		AuthHandler:       authHandler,
		TaskHandler:       taskHandler,
		HealthHandler:     healthHandler,
	})

	// 6. HTTP server.
	srv := &http.Server{
		Addr:         ":" + cfg.Server.Port,
		Handler:      router,
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
	}

	// GO CONCEPT — running the (blocking) server on its own goroutine:
	// srv.ListenAndServe() blocks until the server stops, so it must run
	// on a separate goroutine from main() — otherwise main() could never
	// reach the signal.Notify/<-quit code below that's needed to trigger a
	// graceful shutdown in the first place.
	go func() {
		zapLogger.Info("http server listening", zap.String("addr", srv.Addr))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			zapLogger.Fatal("http server failed", zap.Error(err))
		}
	}()

	// 7. Block the main goroutine until an interrupt/terminate signal
	// arrives. `quit` is buffered (size 1) per signal.Notify's own
	// documented requirement: if the signal arrives before this goroutine
	// is ready to receive it, it must not be lost.
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	zapLogger.Info("shutdown signal received, starting graceful shutdown")

	// 8. Graceful shutdown — ordered so nothing in flight is silently
	// dropped, bounded so a stuck component can never hang the process
	// forever. Each step gets the same overall deadline; a slow step
	// simply leaves less time for the ones after it.
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
	defer cancelShutdown()

	// Step 8a — stop accepting new connections and wait for in-flight
	// HTTP handlers to return. Handlers here return almost immediately:
	// TaskHandler.Create's call into the service fires the notifier
	// goroutine and does not wait for it (see internal/service's
	// CreateTask), so this step is not where notification delivery is
	// guaranteed — that's steps 8b–8d below.
	if err := srv.Shutdown(shutdownCtx); err != nil {
		zapLogger.Error("http server graceful shutdown failed", zap.Error(err))
	} else {
		zapLogger.Info("http server stopped accepting new connections")
	}

	// Step 8b — wait for any NotifyTaskCreated goroutines that were still
	// running when their originating request's handler returned. Doing
	// this BEFORE cancelling the worker (step 8c) matters: the worker is
	// still actively draining the channel right now, so these sends
	// succeed immediately instead of racing the worker's shutdown.
	if err := taskNotifier.WaitInFlight(shutdownCtx); err != nil {
		zapLogger.Warn("timed out waiting for in-flight task notifications", zap.Error(err))
	}

	// Step 8c — now it's safe to tell the background worker to stop. It
	// will drain whatever is left in the channel's buffer before Run()
	// actually returns (see internal/notifier's drainRemaining).
	cancelWorkerCtx()

	// Step 8d — wait for the worker goroutine to actually finish, so the
	// process never exits mid-drain.
	if err := taskNotifier.WaitWorkerDone(shutdownCtx); err != nil {
		zapLogger.Warn("timed out waiting for notification worker to stop", zap.Error(err))
	} else {
		zapLogger.Info("notification worker stopped cleanly")
	}

	// Step 8e — close the database connection pool last, since nothing
	// above touches it directly (HTTP handlers already stopped in 8a).
	//
	// GO CONCEPT — proper error handling on cleanup paths: db.DB() can
	// itself fail (e.g. the pool was never fully initialized); we check
	// that error explicitly rather than assuming Close() is always safe
	// to call, and we log — rather than ignore — a failure from Close()
	// itself, since a leaked connection pool is worth knowing about even
	// though the process is exiting anyway.
	sqlDB, err := db.DB()
	if err != nil {
		zapLogger.Error("failed to get underlying sql.DB for shutdown", zap.Error(err))
	} else if err := sqlDB.Close(); err != nil {
		zapLogger.Error("failed to close database connection pool", zap.Error(err))
	}

	zapLogger.Info("server stopped cleanly")
}
