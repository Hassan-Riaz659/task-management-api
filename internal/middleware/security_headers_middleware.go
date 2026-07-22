package middleware

import "github.com/gin-gonic/gin"

// SecurityHeaders sets a small set of defensive HTTP response headers on
// every response. None of these replace real security controls (auth,
// input validation, TLS termination upstream) — they're cheap, well-
// understood mitigations against browser-side attack classes that cost
// nothing to apply universally, which is exactly why they're commonly
// checked for in a backend code review.
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Stops browsers from MIME-sniffing a response away from the
		// declared Content-Type — relevant if this API's error/success
		// JSON were ever rendered somewhere an attacker controls part of
		// the body (e.g. an error message echoing back attacker input).
		c.Header("X-Content-Type-Options", "nosniff")

		// This API returns JSON, never HTML meant to be framed, so refuse
		// framing outright rather than leaving it open to clickjacking.
		c.Header("X-Frame-Options", "DENY")

		// Avoid leaking full request URLs (which may contain query
		// parameters like ?search=) to third-party origins via the
		// Referer header on any outbound link/resource this response
		// might trigger.
		c.Header("Referrer-Policy", "no-referrer")

		// Disable legacy/rarely-needed browser features by default; each
		// can be re-enabled deliberately if a future endpoint needs it.
		c.Header("Permissions-Policy", "geolocation=(), microphone=(), camera=()")

		// HSTS: once a client has reached this API over HTTPS, tell it to
		// only ever do so for the next year. Harmless to send over plain
		// HTTP (browsers ignore it there), and one less thing to
		// remember to add once TLS termination is in place in front of
		// this service.
		c.Header("Strict-Transport-Security", "max-age=31536000; includeSubDomains")

		c.Next()
	}
}
