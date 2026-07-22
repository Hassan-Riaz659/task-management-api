package middleware

import (
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// requestLoggerContextKey is the Gin context key under which a
// per-request, request-ID-scoped *zap.Logger is stored, so downstream
// code (including utils.RespondError) can log with the request ID
// automatically attached.
const requestLoggerContextKey = "logger"

// RequestIDHeader is the header clients may set (and that responses always
// echo back) to correlate a request across distributed logs/traces.
const RequestIDHeader = "X-Request-ID"

// RequestLogger builds a Gin middleware that logs one structured line per
// request (method, path, status, latency, client IP, request ID) and
// injects a request-scoped logger into the Gin context.
func RequestLogger(base *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := c.GetHeader(RequestIDHeader)
		if requestID == "" {
			requestID = uuid.New().String()
		}
		c.Writer.Header().Set(RequestIDHeader, requestID)

		reqLogger := base.With(zap.String("request_id", requestID))
		c.Set(requestLoggerContextKey, reqLogger)

		start := time.Now()
		c.Next()
		latency := time.Since(start)

		fields := []zap.Field{
			zap.String("method", c.Request.Method),
			zap.String("path", c.Request.URL.Path),
			zap.Int("status", c.Writer.Status()),
			zap.Duration("latency", latency),
			zap.String("client_ip", c.ClientIP()),
			zap.String("request_id", requestID),
		}

		if len(c.Errors) > 0 {
			fields = append(fields, zap.String("errors", c.Errors.String()))
		}

		switch {
		case c.Writer.Status() >= 500:
			base.Error("request completed", fields...)
		case c.Writer.Status() >= 400:
			base.Warn("request completed", fields...)
		default:
			base.Info("request completed", fields...)
		}
	}
}
