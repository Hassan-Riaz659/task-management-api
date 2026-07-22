package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hassanterhana/task-management-api/internal/middleware"
)

// TestTimeout_DeadlineExpires verifies that a handler which waits on the
// request context observes context.DeadlineExceeded once the configured
// timeout elapses — this is the mechanism the whole middleware exists to
// provide: a slow downstream call (a stuck DB query, in production) gets
// cancelled instead of running forever.
func TestTimeout_DeadlineExpires(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(middleware.Timeout(20 * time.Millisecond))

	var observedErr error
	router.GET("/slow", func(c *gin.Context) {
		select {
		case <-time.After(500 * time.Millisecond):
		case <-c.Request.Context().Done():
			observedErr = c.Request.Context().Err()
		}
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/slow", nil)
	w := httptest.NewRecorder()

	start := time.Now()
	router.ServeHTTP(w, req)
	elapsed := time.Since(start)

	require.ErrorIs(t, observedErr, context.DeadlineExceeded)
	assert.Less(t, elapsed, 200*time.Millisecond, "handler should have been unblocked by the timeout, not the full 500ms sleep")
}

// TestTimeout_FastHandlerUnaffected verifies the middleware doesn't
// interfere with requests that complete well within the timeout — it
// should be invisible to normal traffic.
func TestTimeout_FastHandlerUnaffected(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(middleware.Timeout(time.Second))
	router.GET("/fast", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	req := httptest.NewRequest(http.MethodGet, "/fast", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}
