// Package repository is the data-access layer. Each repository exposes a
// small interface expressed in domain terms ("FindByEmail", not "SELECT
// ... WHERE") so the service layer can depend on the interface rather than
// on GORM or PostgreSQL directly. That indirection is what makes services
// unit-testable with an in-memory fake/mock instead of a real database.
//
// Repositories deliberately return raw errors (including
// gorm.ErrRecordNotFound) rather than the application's *utils.AppError —
// translating a "not found" into an HTTP-shaped error is a service-layer
// concern, not a persistence-layer one.
package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/hassanterhana/task-management-api/internal/models"
)

// ErrNotFound is returned by repository methods when no matching row
// exists. Services compare against this with errors.Is to decide whether
// to surface a 404 to the client.
var ErrNotFound = errors.New("repository: record not found")

// ErrDuplicateEmail is returned by CreateUser when the email is already
// registered.
var ErrDuplicateEmail = errors.New("repository: email already exists")

// UserRepository defines the persistence operations for User accounts.
type UserRepository interface {
	Create(ctx context.Context, user *models.User) error
	FindByEmail(ctx context.Context, email string) (*models.User, error)
	FindByID(ctx context.Context, id uuid.UUID) (*models.User, error)
	ExistsByEmail(ctx context.Context, email string) (bool, error)
}

type userRepository struct {
	db *gorm.DB
}

// NewUserRepository builds a GORM-backed UserRepository.
func NewUserRepository(db *gorm.DB) UserRepository {
	return &userRepository{db: db}
}

func (r *userRepository) Create(ctx context.Context, user *models.User) error {
	if err := r.db.WithContext(ctx).Create(user).Error; err != nil {
		if isUniqueViolation(err) {
			return ErrDuplicateEmail
		}
		return fmt.Errorf("user_repository: create: %w", err)
	}
	return nil
}

func (r *userRepository) FindByEmail(ctx context.Context, email string) (*models.User, error) {
	var user models.User
	err := r.db.WithContext(ctx).Where("email = ?", email).First(&user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("user_repository: find_by_email: %w", err)
	}
	return &user, nil
}

func (r *userRepository) FindByID(ctx context.Context, id uuid.UUID) (*models.User, error) {
	var user models.User
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("user_repository: find_by_id: %w", err)
	}
	return &user, nil
}

func (r *userRepository) ExistsByEmail(ctx context.Context, email string) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&models.User{}).Where("email = ?", email).Count(&count).Error; err != nil {
		return false, fmt.Errorf("user_repository: exists_by_email: %w", err)
	}
	return count > 0, nil
}
