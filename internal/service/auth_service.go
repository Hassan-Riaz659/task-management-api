// Package service holds the application's business logic. Services sit
// between handlers (HTTP concerns) and repositories (persistence
// concerns): they enforce business rules, coordinate multiple repository
// calls when needed, and are the layer unit tests target most heavily
// because they can be exercised against mocked repositories with no real
// database.
package service

import (
	"context"
	"errors"

	"github.com/hassanterhana/task-management-api/internal/auth"
	"github.com/hassanterhana/task-management-api/internal/models"
	"github.com/hassanterhana/task-management-api/internal/repository"
	"github.com/hassanterhana/task-management-api/internal/utils"
)

// AuthService defines the business operations for registration and login.
type AuthService interface {
	Register(ctx context.Context, req models.RegisterRequest) (*models.AuthResponse, error)
	Login(ctx context.Context, req models.LoginRequest) (*models.AuthResponse, error)
}

type authService struct {
	userRepo     repository.UserRepository
	tokenManager auth.TokenManager
	tokenTTLSecs int64
}

// NewAuthService builds an AuthService.
func NewAuthService(userRepo repository.UserRepository, tokenManager auth.TokenManager, tokenTTLSecs int64) AuthService {
	return &authService{
		userRepo:     userRepo,
		tokenManager: tokenManager,
		tokenTTLSecs: tokenTTLSecs,
	}
}

// Register creates a new user account with a bcrypt-hashed password and
// immediately issues an access token, so the client can be logged in
// straight after signing up without a second round trip.
func (s *authService) Register(ctx context.Context, req models.RegisterRequest) (*models.AuthResponse, error) {
	exists, err := s.userRepo.ExistsByEmail(ctx, req.Email)
	if err != nil {
		return nil, utils.NewInternalError(err)
	}
	if exists {
		return nil, utils.NewConflictError("an account with this email already exists")
	}

	passwordHash, err := auth.HashPassword(req.Password)
	if err != nil {
		return nil, utils.NewInternalError(err)
	}

	user := &models.User{
		Email:        req.Email,
		PasswordHash: passwordHash,
	}

	if err := s.userRepo.Create(ctx, user); err != nil {
		if errors.Is(err, repository.ErrDuplicateEmail) {
			return nil, utils.NewConflictError("an account with this email already exists")
		}
		return nil, utils.NewInternalError(err)
	}

	return s.issueAuthResponse(user)
}

// Login verifies credentials and issues a fresh access token. To avoid
// leaking whether an email is registered, both "email not found" and
// "wrong password" surface as the same generic invalid-credentials error.
func (s *authService) Login(ctx context.Context, req models.LoginRequest) (*models.AuthResponse, error) {
	user, err := s.userRepo.FindByEmail(ctx, req.Email)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, utils.NewInvalidCredentialsError()
		}
		return nil, utils.NewInternalError(err)
	}

	if err := auth.ComparePassword(user.PasswordHash, req.Password); err != nil {
		return nil, utils.NewInvalidCredentialsError()
	}

	return s.issueAuthResponse(user)
}

func (s *authService) issueAuthResponse(user *models.User) (*models.AuthResponse, error) {
	token, _, err := s.tokenManager.GenerateToken(user.ID, user.Email)
	if err != nil {
		return nil, utils.NewInternalError(err)
	}

	return &models.AuthResponse{
		AccessToken: token,
		TokenType:   "Bearer",
		ExpiresIn:   s.tokenTTLSecs,
		User:        models.ToUserResponse(user),
	}, nil
}
