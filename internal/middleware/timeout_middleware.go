package middleware

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
)

// Timeout attaches a deadline to every request's context.Context, bounding
// how long any single request may spend inside the handler chain
// (including whatever it awaits downstream: a database query, a future
// outbound HTTP call, etc).
//
// GO CONCEPT — context.WithTimeout on the request context, applied
// synchronously, not via a second goroutine racing the handler:
// A commonly-seen (and commonly-broken) version of this middleware runs
// the handler chain on its own goroutine and select{}s between it
// finishing and the timeout firing, writing a timeout response from
// whichever goroutine loses. That's a bug: if the timeout fires first,
// the original handler goroutine is still running and will still try to
// write to the same gin.Context/ResponseWriter once it finally does
// finish — a data race and, if both goroutines write, a
// "superfluous response.WriteHeader call" at best and a corrupted
// response at worst, since net/http gives no safe way to abandon a
// goroutine mid-handler.
//
// This middleware avoids that class of bug entirely by never introducing
// a second goroutine. It replaces c.Request's context with one that
// carries a deadline, then calls c.Next() and returns — the SAME
// goroutine that Gin already dedicated to this request keeps running the
// rest of the chain, exactly as it would without this middleware. The
// deadline does its work passively: every repository call in this
// codebase threads ctx through to GORM via .WithContext(ctx), so a slow
// query observes ctx.Done() and aborts on its own, surfacing as
// context.DeadlineExceeded — which utils.NewInternalError already
// classifies into a 504 TIMEOUT response (see internal/utils/errors.go).
// There is no scenario here where two goroutines contend over the
// response.
func Timeout(timeout time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
		defer cancel()

		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}
