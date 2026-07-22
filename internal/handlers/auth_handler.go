// Package handlers is the HTTP layer: it parses/validates requests,
// delegates to a service, and shapes the response. Handlers contain no
// business logic — swapping Gin for another HTTP framework should only
// ever require rewriting this package.
package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/hassanterhana/task-management-api/internal/models"
	"github.com/hassanterhana/task-management-api/internal/service"
	"github.com/hassanterhana/task-management-api/internal/utils"
)

// AuthHandler exposes the /register and /login endpoints.
type AuthHandler struct {
	authService service.AuthService
}

// NewAuthHandler builds an AuthHandler.
func NewAuthHandler(authService service.AuthService) *AuthHandler {
	return &AuthHandler{authService: authService}
}

// Register handles POST /register.
//
// @Summary      Register a new user
// @Description  Creates a new user account and returns an access token
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        request body models.RegisterRequest true "Registration payload"
// @Success      201 {object} utils.SuccessResponse{data=models.AuthResponse}
// @Failure      400 {object} utils.ErrorResponse
// @Failure      409 {object} utils.ErrorResponse
// @Router       /register [post]
func (h *AuthHandler) Register(c *gin.Context) {
	var req models.RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.RespondError(c, utils.NewValidationError(formatBindingError(err)))
		return
	}

	resp, err := h.authService.Register(c.Request.Context(), req)
	if err != nil {
		utils.RespondError(c, err)
		return
	}

	utils.RespondSuccess(c, http.StatusCreated, resp)
}

// Login handles POST /login.
//
// @Summary      Authenticate a user
// @Description  Verifies credentials and returns an access token
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        request body models.LoginRequest true "Login payload"
// @Success      200 {object} utils.SuccessResponse{data=models.AuthResponse}
// @Failure      400 {object} utils.ErrorResponse
// @Failure      401 {object} utils.ErrorResponse
// @Router       /login [post]
func (h *AuthHandler) Login(c *gin.Context) {
	var req models.LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.RespondError(c, utils.NewValidationError(formatBindingError(err)))
		return
	}

	resp, err := h.authService.Login(c.Request.Context(), req)
	if err != nil {
		utils.RespondError(c, err)
		return
	}

	utils.RespondSuccess(c, http.StatusOK, resp)
}
