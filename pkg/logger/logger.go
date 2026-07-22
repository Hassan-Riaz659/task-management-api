// Package logger provides a thin, reusable wrapper around zap so the rest
// of the application depends on a small, stable interface rather than a
// specific third-party logging library. It lives under pkg/ (rather than
// internal/) because structured logging setup like this is generic enough
// to be lifted into another project unchanged.
package logger

import (
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// Logger is the application-wide structured logger contract. Handlers,
// services and repositories accept this interface instead of a concrete
// *zap.Logger, which keeps them decoupled from the logging implementation
// and easy to unit test with a no-op logger.
type Logger interface {
	Debug(msg string, fields ...zap.Field)
	Info(msg string, fields ...zap.Field)
	Warn(msg string, fields ...zap.Field)
	Error(msg string, fields ...zap.Field)
	Fatal(msg string, fields ...zap.Field)
	With(fields ...zap.Field) Logger
	Sync() error
	// Zap exposes the underlying *zap.Logger for the handful of places
	// (Gin middleware, GORM's logger adapter) that are written directly
	// against zap. Everything else should depend on the Logger interface
	// above so the concrete logging library stays swappable.
	Zap() *zap.Logger
}

type zapLogger struct {
	l *zap.Logger
}

// New builds a Logger configured for the given environment and level.
// In "production" it emits structured JSON (suitable for log aggregators
// like ELK/Loki); otherwise it emits human-readable, colorized console
// output suited to local development.
func New(env string, level string) Logger {
	var zapCfg zap.Config
	if env == "production" {
		zapCfg = zap.NewProductionConfig()
		zapCfg.EncoderConfig.TimeKey = "timestamp"
		zapCfg.EncoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder
	} else {
		zapCfg = zap.NewDevelopmentConfig()
		zapCfg.EncoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
	}

	zapCfg.Level = zap.NewAtomicLevelAt(parseLevel(level))

	l, err := zapCfg.Build(zap.AddCallerSkip(1))
	if err != nil {
		// Logging setup failing is unrecoverable — there is nothing else
		// to log the error to, so we panic during startup.
		panic("logger: failed to initialize zap logger: " + err.Error())
	}

	return &zapLogger{l: l}
}

// NewNop returns a no-op Logger, useful in unit tests where log output
// would just be noise.
func NewNop() Logger {
	return &zapLogger{l: zap.NewNop()}
}

func parseLevel(level string) zapcore.Level {
	switch level {
	case "debug":
		return zapcore.DebugLevel
	case "warn":
		return zapcore.WarnLevel
	case "error":
		return zapcore.ErrorLevel
	default:
		return zapcore.InfoLevel
	}
}

func (z *zapLogger) Debug(msg string, fields ...zap.Field) { z.l.Debug(msg, fields...) }
func (z *zapLogger) Info(msg string, fields ...zap.Field)  { z.l.Info(msg, fields...) }
func (z *zapLogger) Warn(msg string, fields ...zap.Field)  { z.l.Warn(msg, fields...) }
func (z *zapLogger) Error(msg string, fields ...zap.Field) { z.l.Error(msg, fields...) }
func (z *zapLogger) Fatal(msg string, fields ...zap.Field) { z.l.Fatal(msg, fields...) }

func (z *zapLogger) With(fields ...zap.Field) Logger {
	return &zapLogger{l: z.l.With(fields...)}
}

func (z *zapLogger) Sync() error {
	return z.l.Sync()
}

func (z *zapLogger) Zap() *zap.Logger {
	return z.l
}
