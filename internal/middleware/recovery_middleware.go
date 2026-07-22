package middleware

import (
	"fmt"
	"net/http"
	"runtime/debug"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/hassanterhana/task-management-api/internal/utils"
)

// Recovery builds a Gin middleware that recovers from panics in any
// downstream handler, logs the panic value and a stack trace, and
// responds with a generic 500 instead of letting the connection die or
// leaking a raw Go stack trace to the client.
func Recovery(logger *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				logger.Error("panic recovered",
					zap.Any("panic", r),
					zap.String("path", c.Request.URL.Path),
					zap.ByteString("stack", debug.Stack()),
				)
				utils.RespondError(c, utils.NewInternalError(fmt.Errorf("panic: %v", r)))
				c.AbortWithStatus(http.StatusInternalServerError)
			}
		}()
		c.Next()
	}
}
