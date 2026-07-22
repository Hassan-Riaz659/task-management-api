package auth_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hassanterhana/task-management-api/internal/auth"
)

func TestJWTManager_GenerateAndValidateToken_RoundTrip(t *testing.T) {
	manager := auth.NewJWTManager("a-sufficiently-long-test-secret", time.Hour, "test-issuer")

	userID := uuid.New()
	token, expiresAt, err := manager.GenerateToken(userID, "jane@example.com")
	require.NoError(t, err)
	assert.NotEmpty(t, token)
	assert.WithinDuration(t, time.Now().Add(time.Hour), expiresAt, 5*time.Second)

	claims, err := manager.ValidateToken(token)
	require.NoError(t, err)
	assert.Equal(t, userID, claims.UserID)
	assert.Equal(t, "jane@example.com", claims.Email)
}

func TestJWTManager_ValidateToken_RejectsGarbage(t *testing.T) {
	manager := auth.NewJWTManager("a-sufficiently-long-test-secret", time.Hour, "test-issuer")

	_, err := manager.ValidateToken("not-a-real-jwt")

	require.ErrorIs(t, err, auth.ErrInvalidToken)
}

func TestJWTManager_ValidateToken_RejectsExpiredToken(t *testing.T) {
	// A negative TTL produces a token that is already expired the moment
	// it's issued, letting us test expiry handling without sleeping.
	manager := auth.NewJWTManager("a-sufficiently-long-test-secret", -time.Hour, "test-issuer")

	token, _, err := manager.GenerateToken(uuid.New(), "jane@example.com")
	require.NoError(t, err)

	_, err = manager.ValidateToken(token)
	require.ErrorIs(t, err, auth.ErrInvalidToken)
}

func TestJWTManager_ValidateToken_RejectsTokenSignedWithDifferentSecret(t *testing.T) {
	manager := auth.NewJWTManager("secret-one-is-long-enough", time.Hour, "test-issuer")
	otherManager := auth.NewJWTManager("secret-two-is-long-enough", time.Hour, "test-issuer")

	token, _, err := otherManager.GenerateToken(uuid.New(), "jane@example.com")
	require.NoError(t, err)

	_, err = manager.ValidateToken(token)
	require.ErrorIs(t, err, auth.ErrInvalidToken)
}
