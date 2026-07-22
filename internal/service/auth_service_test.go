package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hassanterhana/task-management-api/internal/auth"
	"github.com/hassanterhana/task-management-api/internal/models"
	"github.com/hassanterhana/task-management-api/internal/repository"
	"github.com/hassanterhana/task-management-api/internal/repository/mocks"
	"github.com/hassanterhana/task-management-api/internal/service"
	"github.com/hassanterhana/task-management-api/internal/utils"
)

func TestAuthService_Register_Success(t *testing.T) {
	var createdUser *models.User

	userRepo := &mocks.UserRepository{
		ExistsByEmailFunc: func(ctx context.Context, email string) (bool, error) {
			return false, nil
		},
		CreateFunc: func(ctx context.Context, user *models.User) error {
			createdUser = user
			return nil
		},
	}
	tokenManager := &auth.FakeTokenManager{
		GenerateTokenFunc: func(userID uuid.UUID, email string) (string, time.Time, error) {
			return "signed-token", time.Now().Add(time.Hour), nil
		},
	}

	svc := service.NewAuthService(userRepo, tokenManager, 3600)

	resp, err := svc.Register(context.Background(), models.RegisterRequest{
		Email:    "jane@example.com",
		Password: "supersecret123",
	})

	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, "signed-token", resp.AccessToken)
	assert.Equal(t, "Bearer", resp.TokenType)
	assert.Equal(t, "jane@example.com", resp.User.Email)

	// The password must never be stored in plaintext.
	require.NotNil(t, createdUser)
	assert.NotEqual(t, "supersecret123", createdUser.PasswordHash)
	assert.NoError(t, auth.ComparePassword(createdUser.PasswordHash, "supersecret123"))
}

func TestAuthService_Register_EmailAlreadyExists(t *testing.T) {
	userRepo := &mocks.UserRepository{
		ExistsByEmailFunc: func(ctx context.Context, email string) (bool, error) {
			return true, nil
		},
	}
	tokenManager := &auth.FakeTokenManager{}

	svc := service.NewAuthService(userRepo, tokenManager, 3600)

	_, err := svc.Register(context.Background(), models.RegisterRequest{
		Email:    "jane@example.com",
		Password: "supersecret123",
	})

	require.Error(t, err)
	var appErr *utils.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, utils.ErrCodeConflict, appErr.Code)
}

func TestAuthService_Login_Success(t *testing.T) {
	hash, err := auth.HashPassword("correct-password")
	require.NoError(t, err)

	existingUser := &models.User{
		ID:           uuid.New(),
		Email:        "jane@example.com",
		PasswordHash: hash,
	}

	userRepo := &mocks.UserRepository{
		FindByEmailFunc: func(ctx context.Context, email string) (*models.User, error) {
			return existingUser, nil
		},
	}
	tokenManager := &auth.FakeTokenManager{}

	svc := service.NewAuthService(userRepo, tokenManager, 3600)

	resp, err := svc.Login(context.Background(), models.LoginRequest{
		Email:    "jane@example.com",
		Password: "correct-password",
	})

	require.NoError(t, err)
	assert.Equal(t, existingUser.ID, resp.User.ID)
}

func TestAuthService_Login_WrongPassword(t *testing.T) {
	hash, err := auth.HashPassword("correct-password")
	require.NoError(t, err)

	userRepo := &mocks.UserRepository{
		FindByEmailFunc: func(ctx context.Context, email string) (*models.User, error) {
			return &models.User{ID: uuid.New(), Email: email, PasswordHash: hash}, nil
		},
	}
	tokenManager := &auth.FakeTokenManager{}

	svc := service.NewAuthService(userRepo, tokenManager, 3600)

	_, err = svc.Login(context.Background(), models.LoginRequest{
		Email:    "jane@example.com",
		Password: "wrong-password",
	})

	require.Error(t, err)
	var appErr *utils.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, utils.ErrCodeInvalidCreds, appErr.Code)
}

func TestAuthService_Login_UserNotFound(t *testing.T) {
	userRepo := &mocks.UserRepository{
		FindByEmailFunc: func(ctx context.Context, email string) (*models.User, error) {
			return nil, repository.ErrNotFound
		},
	}
	tokenManager := &auth.FakeTokenManager{}

	svc := service.NewAuthService(userRepo, tokenManager, 3600)

	_, err := svc.Login(context.Background(), models.LoginRequest{
		Email:    "ghost@example.com",
		Password: "whatever",
	})

	require.Error(t, err)
	var appErr *utils.AppError
	require.ErrorAs(t, err, &appErr)
	// Deliberately the same error as "wrong password" — never leak whether
	// an email is registered.
	assert.Equal(t, utils.ErrCodeInvalidCreds, appErr.Code)
}

func TestAuthService_Register_RepositoryErrorIsWrapped(t *testing.T) {
	userRepo := &mocks.UserRepository{
		ExistsByEmailFunc: func(ctx context.Context, email string) (bool, error) {
			return false, errors.New("connection refused")
		},
	}
	tokenManager := &auth.FakeTokenManager{}

	svc := service.NewAuthService(userRepo, tokenManager, 3600)

	_, err := svc.Register(context.Background(), models.RegisterRequest{
		Email:    "jane@example.com",
		Password: "supersecret123",
	})

	require.Error(t, err)
	var appErr *utils.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, utils.ErrCodeInternal, appErr.Code)
}
