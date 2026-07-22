package auth_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hassanterhana/task-management-api/internal/auth"
)

func TestHashPassword_ProducesVerifiableHash(t *testing.T) {
	hash, err := auth.HashPassword("correct-horse-battery-staple")
	require.NoError(t, err)
	assert.NotEqual(t, "correct-horse-battery-staple", hash)

	err = auth.ComparePassword(hash, "correct-horse-battery-staple")
	assert.NoError(t, err)
}

func TestHashPassword_SameInputProducesDifferentHashes(t *testing.T) {
	// bcrypt embeds a random salt, so hashing the same password twice
	// must never produce the same output — this guards against a
	// regression to a non-salted or deterministic hashing scheme.
	hash1, err := auth.HashPassword("same-password")
	require.NoError(t, err)
	hash2, err := auth.HashPassword("same-password")
	require.NoError(t, err)

	assert.NotEqual(t, hash1, hash2)
}

func TestComparePassword_WrongPasswordFails(t *testing.T) {
	hash, err := auth.HashPassword("the-real-password")
	require.NoError(t, err)

	err = auth.ComparePassword(hash, "not-the-real-password")
	assert.ErrorIs(t, err, auth.ErrPasswordMismatch)
}
