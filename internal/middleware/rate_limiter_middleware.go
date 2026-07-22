package middleware

import (
	"context"
	"net"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"

	"github.com/hassanterhana/task-management-api/internal/utils"
)

// visitor pairs a per-client token-bucket limiter with the last time that
// client was seen, so CleanupLoop can evict entries nobody has used in a
// while instead of letting the map grow forever.
type visitor struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// IPRateLimiter is a per-client-IP token-bucket rate limiter.
//
// GO CONCEPT — golang.org/x/time/rate is the standard library-adjacent
// token bucket implementation: it refills at RequestsPerSecond and allows
// bursts up to Burst before blocking/rejecting. One *rate.Limiter per
// client IP is the standard shape for "protect this API from any single
// abusive caller" without punishing every other client for one bad actor.
//
// GO CONCEPT — sync.RWMutex for a read-mostly shared map:
// Every request takes the read lock to look up its visitor (cheap, and
// many requests can hold it concurrently); only the rarer "first time
// we've seen this IP" and the periodic cleanup path need the write lock.
// A plain sync.Mutex would work too, but would serialize every request
// through the limiter even though almost all of them are just reads.
type IPRateLimiter struct {
	mu       sync.RWMutex
	visitors map[string]*visitor
	rps      rate.Limit
	burst    int
}

// NewIPRateLimiter builds a limiter that allows each distinct client IP
// requestsPerSecond sustained requests, with bursts up to burst.
func NewIPRateLimiter(requestsPerSecond float64, burst int) *IPRateLimiter {
	return &IPRateLimiter{
		visitors: make(map[string]*visitor),
		rps:      rate.Limit(requestsPerSecond),
		burst:    burst,
	}
}

func (l *IPRateLimiter) getVisitor(ip string) *rate.Limiter {
	l.mu.RLock()
	v, ok := l.visitors[ip]
	l.mu.RUnlock()
	if ok {
		l.mu.Lock()
		v.lastSeen = time.Now()
		l.mu.Unlock()
		return v.limiter
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	// Re-check under the write lock: another goroutine may have created
	// this visitor between our RUnlock above and this Lock (the classic
	// check-then-act race on a map guarded by an RWMutex).
	if v, ok := l.visitors[ip]; ok {
		v.lastSeen = time.Now()
		return v.limiter
	}
	limiter := rate.NewLimiter(l.rps, l.burst)
	l.visitors[ip] = &visitor{limiter: limiter, lastSeen: time.Now()}
	return limiter
}

// CleanupLoop periodically evicts visitors that haven't made a request in
// staleAfter, so a limiter that runs for weeks doesn't accumulate an
// unbounded map entry for every distinct IP that has ever connected —
// exactly the same "long-lived background worker, stopped via context
// cancellation" shape as internal/notifier.TaskNotifier.Run, reused here
// for a different purpose.
func (l *IPRateLimiter) CleanupLoop(ctx context.Context, interval, staleAfter time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			cutoff := time.Now().Add(-staleAfter)
			l.mu.Lock()
			for ip, v := range l.visitors {
				if v.lastSeen.Before(cutoff) {
					delete(l.visitors, ip)
				}
			}
			l.mu.Unlock()

		case <-ctx.Done():
			return
		}
	}
}

// Middleware returns a Gin handler that rejects requests exceeding this
// limiter's per-IP rate with 429 Too Many Requests.
func (l *IPRateLimiter) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := clientIP(c)
		if !l.getVisitor(ip).Allow() {
			// GO CONCEPT / HTTP correctness: response headers must be set
			// BEFORE the body is written — net/http flushes headers the
			// moment the first byte of the body goes out, and anything
			// set afterward is silently dropped. utils.RespondError calls
			// c.JSON, which writes the body immediately, so Retry-After
			// has to be set first or a client would never see it despite
			// this code "setting" it without error.
			c.Header("Retry-After", "1")
			utils.RespondError(c, utils.NewTooManyRequestsError())
			c.Abort()
			return
		}
		c.Next()
	}
}

// clientIP prefers Gin's own ClientIP() resolution, which already honors
// the configured TrustedProxies (see router.SetTrustedProxies in
// cmd/api/main.go) — i.e. it only trusts X-Forwarded-For/X-Real-IP when
// the immediate peer is a configured trusted proxy, and falls back to the
// raw connection's remote address otherwise. Rate limiting on an
// attacker-controlled header instead of this would let any client rotate
// through fake IPs in that header to bypass the limit entirely.
func clientIP(c *gin.Context) string {
	if ip := c.ClientIP(); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(c.Request.RemoteAddr)
	if err != nil {
		return c.Request.RemoteAddr
	}
	return host
}
