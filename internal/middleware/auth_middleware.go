// Package middleware holds cross-cutting HTTP concerns — authentication,
// request logging, panic recovery, CORS — that wrap every (or a subset
// of) request(s), as opposed to internal/handlers, which contains
// endpoint-specific logic.
package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/hassanterhana/task-management-api/internal/auth"
	"github.com/hassanterhana/task-management-api/internal/utils"
)

// Context keys used to pass the authenticated identity down to handlers.
// Using unexported-style string constants (rather than raw string
// literals scattered around) avoids typos causing silent context misses.
const (
	ContextKeyUserID = "auth_user_id"
	ContextKeyEmail  = "auth_user_email"
)

// RequireAuth builds a Gin middleware that enforces a valid JWT bearer
// token on every request it wraps. On success it stores the
// authenticated user's ID and email in the Gin context for handlers to
// read via UserIDFromContext. On failure it aborts the chain with 401
// before any handler runs.
func RequireAuth(tokenManager auth.TokenManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		if header == "" {
			utils.RespondError(c, utils.NewUnauthorizedError("missing Authorization header"))
			c.Abort()
			return
		}

		parts := strings.SplitN(header, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			utils.RespondError(c, utils.NewUnauthorizedError("Authorization header must be in the form: Bearer <token>"))
			c.Abort()
			return
		}

		claims, err := tokenManager.ValidateToken(parts[1])
		if err != nil {
			utils.RespondError(c, utils.NewUnauthorizedError("invalid or expired token"))
			c.Abort()
			return
		}

		c.Set(ContextKeyUserID, claims.UserID)
		c.Set(ContextKeyEmail, claims.Email)
		c.Next()
	}
}

// UserIDFromContext extracts the authenticated user's ID that RequireAuth
// stored in the Gin context. It is only ever meaningfully populated on
// routes protected by RequireAuth; the bool return makes that contract
// explicit at every call site instead of trusting a zero-value UUID.
func UserIDFromContext(c *gin.Context) (uuid.UUID, bool) {
	v, ok := c.Get(ContextKeyUserID)
	if !ok {
		return uuid.Nil, false
	}
	id, ok := v.(uuid.UUID)
	return id, ok
}
