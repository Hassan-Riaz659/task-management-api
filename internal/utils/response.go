package utils

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// SuccessResponse is the consistent envelope used for every successful
// response body in the API, so API consumers always know where to look
// for the payload regardless of endpoint.
type SuccessResponse struct {
	Data any `json:"data"`
}

// ErrorResponse is the consistent envelope used for every error response.
type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

// ErrorBody carries the machine-readable code and human-readable message
// for a failed request.
type ErrorBody struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

// RespondSuccess writes a 2xx JSON response wrapped in the standard
// success envelope.
func RespondSuccess(c *gin.Context, status int, data any) {
	c.JSON(status, SuccessResponse{Data: data})
}

// RespondError inspects the given error and writes the appropriate JSON
// error response. If err is (or wraps) an *AppError, its Status/Code/Message
// are used directly. Otherwise it is treated as an unexpected internal
// error: the real error is logged server-side (via the logger stashed in
// the Gin context by the logging middleware, if present) and a generic
// message is returned to the client so internals are never leaked.
func RespondError(c *gin.Context, err error) {
	var appErr *AppError
	if errors.As(err, &appErr) {
		if appErr.Status >= http.StatusInternalServerError {
			logFromContext(c).Error("internal error",
				zap.String("code", string(appErr.Code)),
				zap.Error(appErr),
			)
		}
		c.JSON(appErr.Status, ErrorResponse{
			Error: ErrorBody{Code: appErr.Code, Message: appErr.Message},
		})
		return
	}

	logFromContext(c).Error("unhandled error", zap.Error(err))
	c.JSON(http.StatusInternalServerError, ErrorResponse{
		Error: ErrorBody{Code: ErrCodeInternal, Message: "an unexpected error occurred"},
	})
}

// loggerContextKey is the Gin context key the logging middleware stores
// the request-scoped logger under.
const loggerContextKey = "logger"

func logFromContext(c *gin.Context) *zap.Logger {
	if v, ok := c.Get(loggerContextKey); ok {
		if l, ok := v.(*zap.Logger); ok {
			return l
		}
	}
	return zap.NewNop()
}
