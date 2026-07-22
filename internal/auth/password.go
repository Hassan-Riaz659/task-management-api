package auth

import (
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// ErrPasswordMismatch is returned by ComparePassword when the supplied
// plaintext password does not match the stored hash.
var ErrPasswordMismatch = errors.New("auth: password does not match")

// bcryptCost governs how expensive hashing is. 12 is a reasonable default
// in 2026 hardware terms: expensive enough to resist brute-forcing, cheap
// enough not to noticeably slow down login/register requests.
const bcryptCost = 12

// HashPassword returns the bcrypt hash of a plaintext password. bcrypt
// embeds a random salt in its output, so no separate salt storage or
// handling is required.
func HashPassword(plaintext string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(plaintext), bcryptCost)
	if err != nil {
		return "", fmt.Errorf("auth: failed to hash password: %w", err)
	}
	return string(hash), nil
}

// ComparePassword checks a plaintext password against a stored bcrypt
// hash in constant time (bcrypt handles this internally), returning
// ErrPasswordMismatch if they don't match.
func ComparePassword(hash, plaintext string) error {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(plaintext))
	if err != nil {
		return ErrPasswordMismatch
	}
	return nil
}
