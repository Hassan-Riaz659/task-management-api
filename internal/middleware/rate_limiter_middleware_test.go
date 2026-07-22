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

func newTestRouter(mw gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(mw)
	router.GET("/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	return router
}

// TestIPRateLimiter_AllowsWithinBurstThenRejects verifies the core
// contract: a client may make up to `burst` requests instantly, and the
// next one is rejected with 429 — the token bucket's defining behavior.
func TestIPRateLimiter_AllowsWithinBurstThenRejects(t *testing.T) {
	limiter := middleware.NewIPRateLimiter(0.001, 2) // effectively no refill during the test
	router := newTestRouter(limiter.Middleware())

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/ping", nil)
		req.RemoteAddr = "10.0.0.1:1234"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, "request %d within burst should succeed", i+1)
	}

	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.RemoteAddr = "10.0.0.1:1234"
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusTooManyRequests, w.Code)
	assert.Contains(t, w.Body.String(), "TOO_MANY_REQUESTS")

	// Regression test: Retry-After must actually reach the client. Gin/
	// net/http flush response headers the instant the body starts being
	// written, so setting this header AFTER utils.RespondError (which
	// calls c.JSON and therefore writes the body) would be silently
	// dropped — a real bug caught by manual smoke testing, not by a type
	// system, which is exactly why it's pinned down here.
	assert.NotEmpty(t, w.Header().Get("Retry-After"), "Retry-After header must be set before the response body is written")
}

// TestIPRateLimiter_TracksClientsIndependently verifies that one client
// exhausting its burst does not affect a different client IP — the entire
// point of keying the limiter map by IP instead of using one global
// limiter for all traffic.
func TestIPRateLimiter_TracksClientsIndependently(t *testing.T) {
	limiter := middleware.NewIPRateLimiter(0.001, 1)
	router := newTestRouter(limiter.Middleware())

	reqA := httptest.NewRequest(http.MethodGet, "/ping", nil)
	reqA.RemoteAddr = "10.0.0.1:1111"
	wA := httptest.NewRecorder()
	router.ServeHTTP(wA, reqA)
	require.Equal(t, http.StatusOK, wA.Code)

	// Client A is now out of tokens.
	reqA2 := httptest.NewRequest(http.MethodGet, "/ping", nil)
	reqA2.RemoteAddr = "10.0.0.1:1111"
	wA2 := httptest.NewRecorder()
	router.ServeHTTP(wA2, reqA2)
	require.Equal(t, http.StatusTooManyRequests, wA2.Code)

	// Client B, a different IP, should still be allowed.
	reqB := httptest.NewRequest(http.MethodGet, "/ping", nil)
	reqB.RemoteAddr = "10.0.0.2:2222"
	wB := httptest.NewRecorder()
	router.ServeHTTP(wB, reqB)
	assert.Equal(t, http.StatusOK, wB.Code)
}

// TestIPRateLimiter_CleanupLoop_EvictsStaleVisitors exercises the
// background cleanup goroutine directly: after a visitor's lastSeen falls
// outside staleAfter, the next tick should evict it. We can't reach into
// the unexported visitors map from this external test package, so this is
// verified behaviorally: evicting a "used up" visitor and then seeing a
// fresh request from the same IP succeed again proves its bucket was
// reset (a brand-new limiter, not the exhausted one).
func TestIPRateLimiter_CleanupLoop_EvictsStaleVisitors(t *testing.T) {
	limiter := middleware.NewIPRateLimiter(0.001, 1)
	router := newTestRouter(limiter.Middleware())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go limiter.CleanupLoop(ctx, 20*time.Millisecond, 30*time.Millisecond)

	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.RemoteAddr = "10.0.0.9:9999"
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	// Immediately exhausted — the single burst token is spent.
	req2 := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req2.RemoteAddr = "10.0.0.9:9999"
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, req2)
	require.Equal(t, http.StatusTooManyRequests, w2.Code)

	// Wait long enough for the cleanup loop to have evicted this IP's
	// entry at least once (staleAfter=30ms, tick every 20ms).
	time.Sleep(150 * time.Millisecond)

	req3 := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req3.RemoteAddr = "10.0.0.9:9999"
	w3 := httptest.NewRecorder()
	router.ServeHTTP(w3, req3)
	assert.Equal(t, http.StatusOK, w3.Code, "eviction should have reset this client's bucket")
}
