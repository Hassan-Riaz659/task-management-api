// Package auth contains security-sensitive code that is kept small and
// isolated on purpose: JWT issuance/validation and password hashing. Both
// concerns are easy to get subtly wrong, so they live in one well-tested
// package rather than being duplicated across handlers or services.
package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// ErrInvalidToken is returned for any token that fails parsing, signature
// verification, or claim validation (including expiry).
var ErrInvalidToken = errors.New("auth: invalid or expired token")

// Claims are the custom JWT claims embedded in every access token issued
// by this service.
type Claims struct {
	UserID uuid.UUID `json:"user_id"`
	Email  string    `json:"email"`
	jwt.RegisteredClaims
}

// TokenManager generates and validates JWT access tokens. It is defined as
// an interface so handlers/services depend on the abstraction, and tests
// can supply a fake implementation without needing a real secret.
type TokenManager interface {
	GenerateToken(userID uuid.UUID, email string) (string, time.Time, error)
	ValidateToken(tokenString string) (*Claims, error)
}

type jwtManager struct {
	secret []byte
	ttl    time.Duration
	issuer string
}

// NewJWTManager builds a TokenManager backed by HMAC-SHA256 (HS256) signed
// tokens using the given secret, issuer and time-to-live.
func NewJWTManager(secret string, ttl time.Duration, issuer string) TokenManager {
	return &jwtManager{secret: []byte(secret), ttl: ttl, issuer: issuer}
}

// GenerateToken issues a signed JWT for the given user, returning the
// token string and its absolute expiry time.
func (m *jwtManager) GenerateToken(userID uuid.UUID, email string) (string, time.Time, error) {
	now := time.Now()
	expiresAt := now.Add(m.ttl)

	claims := &Claims{
		UserID: userID,
		Email:  email,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			Issuer:    m.issuer,
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("auth: failed to sign token: %w", err)
	}

	return signed, expiresAt, nil
}

// ValidateToken parses and verifies tokenString, returning its claims if
// (and only if) the signature is valid, it is not expired, and the
// signing method matches what we expect (defending against algorithm
// confusion attacks, e.g. a token forged with "alg: none").
func (m *jwtManager) ValidateToken(tokenString string) (*Claims, error) {
	claims := &Claims{}

	token, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("auth: unexpected signing method: %v", t.Header["alg"])
		}
		return m.secret, nil
	})

	if err != nil {
		return nil, ErrInvalidToken
	}

	if !token.Valid {
		return nil, ErrInvalidToken
	}

	return claims, nil
}
