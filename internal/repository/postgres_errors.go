package repository

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// pgUniqueViolationCode is the PostgreSQL SQLSTATE code for a unique
// constraint violation (23505).
const pgUniqueViolationCode = "23505"

// isUniqueViolation inspects err to determine whether it represents a
// PostgreSQL unique constraint violation, so callers can translate it into
// a domain-specific "already exists" error instead of a generic failure.
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == pgUniqueViolationCode
	}
	return false
}
