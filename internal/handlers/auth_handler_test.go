package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hassanterhana/task-management-api/internal/handlers"
	"github.com/hassanterhana/task-management-api/internal/models"
	"github.com/hassanterhana/task-management-api/internal/utils"
)

// fakeAuthService is a minimal test double for service.AuthService, letting
// each test control exactly what the "business logic" layer returns
// without needing a database.
type fakeAuthService struct {
	registerFunc func(ctx context.Context, req models.RegisterRequest) (*models.AuthResponse, error)
	loginFunc    func(ctx context.Context, req models.LoginRequest) (*models.AuthResponse, error)
}

func (f *fakeAuthService) Register(ctx context.Context, req models.RegisterRequest) (*models.AuthResponse, error) {
	return f.registerFunc(ctx, req)
}

func (f *fakeAuthService) Login(ctx context.Context, req models.LoginRequest) (*models.AuthResponse, error) {
	return f.loginFunc(ctx, req)
}

func newTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	return gin.New()
}

func TestAuthHandler_Register_Success(t *testing.T) {
	router := newTestRouter()
	svc := &fakeAuthService{
		registerFunc: func(ctx context.Context, req models.RegisterRequest) (*models.AuthResponse, error) {
			return &models.AuthResponse{
				AccessToken: "token-123",
				TokenType:   "Bearer",
				ExpiresIn:   3600,
				User:        models.UserResponse{Email: req.Email},
			}, nil
		},
	}
	router.POST("/register", handlers.NewAuthHandler(svc).Register)

	body, _ := json.Marshal(models.RegisterRequest{Email: "jane@example.com", Password: "supersecret123"})
	req := httptest.NewRequest(http.MethodPost, "/register", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusCreated, rec.Code)

	var resp utils.SuccessResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
}

func TestAuthHandler_Register_InvalidPayloadReturns400(t *testing.T) {
	router := newTestRouter()
	svc := &fakeAuthService{
		registerFunc: func(ctx context.Context, req models.RegisterRequest) (*models.AuthResponse, error) {
			t.Fatal("service should not be called when validation fails")
			return nil, nil
		},
	}
	router.POST("/register", handlers.NewAuthHandler(svc).Register)

	// Missing password and an invalid email — should be rejected by
	// binding validation before the handler ever calls the service.
	body := []byte(`{"email":"not-an-email"}`)
	req := httptest.NewRequest(http.MethodPost, "/register", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestAuthHandler_Login_ServiceErrorPropagatesStatusCode(t *testing.T) {
	router := newTestRouter()
	svc := &fakeAuthService{
		loginFunc: func(ctx context.Context, req models.LoginRequest) (*models.AuthResponse, error) {
			return nil, utils.NewInvalidCredentialsError()
		},
	}
	router.POST("/login", handlers.NewAuthHandler(svc).Login)

	body, _ := json.Marshal(models.LoginRequest{Email: "jane@example.com", Password: "wrong"})
	req := httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	var errResp utils.ErrorResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &errResp))
	assert.Equal(t, utils.ErrCodeInvalidCreds, errResp.Error.Code)
}
