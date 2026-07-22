package utils_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hassanterhana/task-management-api/internal/utils"
)

// TestNewInternalError_ClassifiesContextErrors verifies the wrapping
// behavior that lets a deadline-exceeded/canceled database call surface as
// a distinct, correctly-coded HTTP response instead of a generic 500 — see
// the GO CONCEPT comment on NewInternalError for why this distinction
// matters operationally.
func TestNewInternalError_ClassifiesContextErrors(t *testing.T) {
	t.Run("deadline exceeded maps to 504 TIMEOUT", func(t *testing.T) {
		wrapped := fmt.Errorf("task_repository: list_by_user: %w", context.DeadlineExceeded)
		appErr := utils.NewInternalError(wrapped)

		assert.Equal(t, utils.ErrCodeTimeout, appErr.Code)
		assert.Equal(t, http.StatusGatewayTimeout, appErr.Status)
		assert.True(t, errors.Is(appErr, context.DeadlineExceeded))
	})

	t.Run("canceled maps to 499 CLIENT_CLOSED_REQUEST", func(t *testing.T) {
		wrapped := fmt.Errorf("task_repository: create: %w", context.Canceled)
		appErr := utils.NewInternalError(wrapped)

		assert.Equal(t, utils.ErrCodeCanceled, appErr.Code)
		assert.Equal(t, 499, appErr.Status)
		assert.True(t, errors.Is(appErr, context.Canceled))
	})

	t.Run("other errors remain generic 500", func(t *testing.T) {
		appErr := utils.NewInternalError(errors.New("connection refused"))

		assert.Equal(t, utils.ErrCodeInternal, appErr.Code)
		assert.Equal(t, http.StatusInternalServerError, appErr.Status)
	})
}

func TestNewTooManyRequestsError(t *testing.T) {
	appErr := utils.NewTooManyRequestsError()

	require.Equal(t, utils.ErrCodeTooManyRequests, appErr.Code)
	assert.Equal(t, http.StatusTooManyRequests, appErr.Status)
}
