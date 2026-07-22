package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// User represents an authenticated account. Passwords are never stored or
// serialized in plaintext: PasswordHash holds the bcrypt digest and is
// excluded from JSON output via `json:"-"`.
type User struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	Email        string    `gorm:"type:varchar(255);uniqueIndex;not null" json:"email"`
	PasswordHash string    `gorm:"type:varchar(255);not null" json:"-"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// TableName pins the table name explicitly rather than relying on GORM's
// pluralization guesswork, which keeps the schema predictable as the
// codebase grows.
func (User) TableName() string {
	return "users"
}

// BeforeCreate is a GORM hook that assigns a new UUID primary key before
// the row is inserted, so callers never need to generate IDs themselves
// and we avoid depending on a Postgres extension like uuid-ossp/pgcrypto.
func (u *User) BeforeCreate(tx *gorm.DB) error {
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	return nil
}
