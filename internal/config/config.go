// Package config centralizes all environment-driven configuration for the
// application. It is the ONLY place in the codebase that should read
// environment variables directly — every other package receives already
// validated, typed configuration values through dependency injection.
//
// Keeping configuration in one place makes the application's runtime
// requirements explicit and testable, and prevents "magic" os.Getenv calls
// from being scattered across unrelated packages.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// Config is the fully resolved, typed configuration for the application.
type Config struct {
	App       AppConfig
	Server    ServerConfig
	Database  DatabaseConfig
	JWT       JWTConfig
	Log       LogConfig
	CORS      CORSConfig
	Notifier  NotifierConfig
	RateLimit RateLimitConfig
}

// AppConfig holds general application metadata.
type AppConfig struct {
	Name string
	Env  string // "development", "staging", "production"
}

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	Port            string
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	ShutdownTimeout time.Duration
	// RequestTimeout bounds how long any single request may run inside the
	// handler chain (see middleware.Timeout). This is distinct from
	// ReadTimeout/WriteTimeout, which bound socket I/O, not handler logic.
	RequestTimeout time.Duration
	// TrustedProxies lists the IP addresses/CIDR ranges of reverse proxies
	// (e.g. an internal load balancer) that are allowed to set
	// X-Forwarded-For/X-Real-IP. Left empty, Gin trusts no proxy and uses
	// the direct connection's IP, which is the safe default: trusting an
	// unconfigured "*" would let any client spoof its own IP and bypass
	// per-IP rate limiting entirely.
	TrustedProxies []string
}

// DatabaseConfig holds PostgreSQL connection settings.
type DatabaseConfig struct {
	Host            string
	Port            string
	User            string
	Password        string
	Name            string
	SSLMode         string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

// DSN builds a PostgreSQL connection string (Data Source Name) from the
// individual database settings.
func (d DatabaseConfig) DSN() string {
	return fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		d.Host, d.Port, d.User, d.Password, d.Name, d.SSLMode,
	)
}

// JWTConfig holds settings for signing and validating JSON Web Tokens.
type JWTConfig struct {
	Secret         string
	AccessTokenTTL time.Duration
	Issuer         string
}

// LogConfig holds logging settings.
type LogConfig struct {
	Level string // "debug", "info", "warn", "error"
	Env   string // "development" (console) or "production" (json)
}

// CORSConfig holds allowed origins for cross-origin requests.
type CORSConfig struct {
	AllowedOrigins []string
}

// NotifierConfig tunes the internal/notifier background worker: how many
// "task created" events its channel can buffer before producers start
// waiting, and how long a producer goroutine waits for buffer space
// before giving up and logging a warning instead of blocking forever.
type NotifierConfig struct {
	BufferSize     int
	EnqueueTimeout time.Duration
}

// RateLimitProfile configures a token-bucket rate limiter: RequestsPerSecond
// is the steady-state refill rate and Burst is the maximum number of
// requests allowed in a single instant before throttling kicks in.
type RateLimitProfile struct {
	RequestsPerSecond float64
	Burst             int
}

// RateLimitConfig groups rate-limit profiles by route class. Auth endpoints
// (/register, /login) get their own, stricter profile since they're the
// most attractive target for credential-stuffing/brute-force scripts —
// applying only one global limit would force a choice between an
// inconveniently strict limit everywhere or a dangerously loose one on
// exactly the routes that need it most.
type RateLimitConfig struct {
	Global RateLimitProfile
	Auth   RateLimitProfile
}

// Load reads a .env file (if present) and then builds a Config from
// environment variables, applying sane defaults and failing fast if any
// required value is missing or malformed. Failing fast at startup is a
// deliberate choice: a misconfigured service should never boot successfully
// and fail mysteriously later at request time.
func Load() (*Config, error) {
	// It is not an error for .env to be absent (e.g. in production the
	// environment is usually injected by the container orchestrator).
	_ = godotenv.Load()

	cfg := &Config{
		App: AppConfig{
			Name: getEnv("APP_NAME", "task-management-api"),
			Env:  getEnv("APP_ENV", "development"),
		},
		Server: ServerConfig{
			Port:            getEnv("SERVER_PORT", "8080"),
			ReadTimeout:     getDurationSeconds("SERVER_READ_TIMEOUT_SECONDS", 15),
			WriteTimeout:    getDurationSeconds("SERVER_WRITE_TIMEOUT_SECONDS", 15),
			ShutdownTimeout: getDurationSeconds("SERVER_SHUTDOWN_TIMEOUT_SECONDS", 10),
			RequestTimeout:  getDurationSeconds("SERVER_REQUEST_TIMEOUT_SECONDS", 10),
			TrustedProxies:  splitAndTrim(getEnv("SERVER_TRUSTED_PROXIES", "")),
		},
		Database: DatabaseConfig{
			Host:            getEnv("DB_HOST", "localhost"),
			Port:            getEnv("DB_PORT", "5432"),
			User:            getEnv("DB_USER", "postgres"),
			Password:        getEnv("DB_PASSWORD", ""),
			Name:            getEnv("DB_NAME", "task_management"),
			SSLMode:         getEnv("DB_SSLMODE", "disable"),
			MaxOpenConns:    getEnvInt("DB_MAX_OPEN_CONNS", 25),
			MaxIdleConns:    getEnvInt("DB_MAX_IDLE_CONNS", 25),
			ConnMaxLifetime: getDurationSeconds("DB_CONN_MAX_LIFETIME_SECONDS", 300),
		},
		JWT: JWTConfig{
			Secret:         getEnv("JWT_SECRET", ""),
			AccessTokenTTL: getDurationSeconds("JWT_ACCESS_TOKEN_TTL_SECONDS", 3600),
			Issuer:         getEnv("JWT_ISSUER", "task-management-api"),
		},
		Log: LogConfig{
			Level: getEnv("LOG_LEVEL", "info"),
			Env:   getEnv("APP_ENV", "development"),
		},
		CORS: CORSConfig{
			AllowedOrigins: splitAndTrim(getEnv("CORS_ALLOWED_ORIGINS", "*")),
		},
		Notifier: NotifierConfig{
			BufferSize:     getEnvInt("NOTIFIER_BUFFER_SIZE", 100),
			EnqueueTimeout: getDurationSeconds("NOTIFIER_ENQUEUE_TIMEOUT_SECONDS", 2),
		},
		RateLimit: RateLimitConfig{
			Global: RateLimitProfile{
				RequestsPerSecond: getEnvFloat("RATE_LIMIT_GLOBAL_RPS", 10),
				Burst:             getEnvInt("RATE_LIMIT_GLOBAL_BURST", 20),
			},
			Auth: RateLimitProfile{
				RequestsPerSecond: getEnvFloat("RATE_LIMIT_AUTH_RPS", 1),
				Burst:             getEnvInt("RATE_LIMIT_AUTH_BURST", 5),
			},
		},
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

// validate enforces required configuration invariants. In particular it
// refuses to start the application with an empty or trivially weak JWT
// secret, since that would silently compromise every issued token.
func (c *Config) validate() error {
	if c.JWT.Secret == "" {
		return fmt.Errorf("config: JWT_SECRET must be set")
	}
	if len(c.JWT.Secret) < 16 {
		return fmt.Errorf("config: JWT_SECRET must be at least 16 characters long")
	}
	if c.Database.Name == "" {
		return fmt.Errorf("config: DB_NAME must be set")
	}
	return nil
}

// IsProduction reports whether the application is running in production.
func (c *Config) IsProduction() bool {
	return strings.EqualFold(c.App.Env, "production")
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	i, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return i
}

func getDurationSeconds(key string, fallbackSeconds int) time.Duration {
	seconds := getEnvInt(key, fallbackSeconds)
	return time.Duration(seconds) * time.Second
}

func getEnvFloat(key string, fallback float64) float64 {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return fallback
	}
	return f
}

func splitAndTrim(csv string) []string {
	parts := strings.Split(csv, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}
