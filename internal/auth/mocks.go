package auth

import (
	"time"

	"github.com/google/uuid"
)

// FakeTokenManager is a configurable, non-cryptographic test double for
// TokenManager. Using a real jwtManager in unit tests would be fine too
// (HS256 is fast), but this lets tests simulate ValidateToken failures
// without needing to construct malformed real tokens.
type FakeTokenManager struct {
	GenerateTokenFunc func(userID uuid.UUID, email string) (string, time.Time, error)
	ValidateTokenFunc func(tokenString string) (*Claims, error)
}

func (f *FakeTokenManager) GenerateToken(userID uuid.UUID, email string) (string, time.Time, error) {
	if f.GenerateTokenFunc != nil {
		return f.GenerateTokenFunc(userID, email)
	}
	return "fake-token", time.Now().Add(time.Hour), nil
}

func (f *FakeTokenManager) ValidateToken(tokenString string) (*Claims, error) {
	if f.ValidateTokenFunc != nil {
		return f.ValidateTokenFunc(tokenString)
	}
	return nil, ErrInvalidToken
}
