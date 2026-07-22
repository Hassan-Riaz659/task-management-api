// dto.go holds the request/response Data Transfer Objects for the API.
// These are intentionally kept separate from the GORM models above:
// request DTOs carry validator "binding" tags for input validation, and
// response DTOs control exactly what shape is returned to clients,
// independent of how the data happens to be stored in the database.
package models

import (
	"time"

	"github.com/google/uuid"
)

// ---- Auth DTOs ----

// RegisterRequest is the payload for POST /register.
type RegisterRequest struct {
	Email    string `json:"email" binding:"required,email" example:"jane.doe@example.com"`
	Password string `json:"password" binding:"required,min=8,max=72" example:"S3curePass!"`
}

// LoginRequest is the payload for POST /login.
type LoginRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required"`
}

// AuthResponse is returned by both register and login on success.
type AuthResponse struct {
	AccessToken string       `json:"access_token"`
	TokenType   string       `json:"token_type"`
	ExpiresIn   int64        `json:"expires_in"` // seconds
	User        UserResponse `json:"user"`
}

// UserResponse is the public-facing shape of a User (no password hash).
type UserResponse struct {
	ID        uuid.UUID `json:"id"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

// ToUserResponse converts a persisted User into its public representation.
func ToUserResponse(u *User) UserResponse {
	return UserResponse{
		ID:        u.ID,
		Email:     u.Email,
		CreatedAt: u.CreatedAt,
	}
}

// ---- Task DTOs ----

// CreateTaskRequest is the payload for POST /tasks.
type CreateTaskRequest struct {
	Title       string `json:"title" binding:"required,min=1,max=255"`
	Description string `json:"description" binding:"max=2000"`
	Status      string `json:"status" binding:"omitempty,oneof=pending in_progress completed"`
}

// UpdateTaskRequest is the payload for PUT /tasks/:id. Fields are pointers
// so a client can distinguish "not provided" from "provided as empty" and
// perform a partial update; at least one field must be present, enforced
// in the service layer.
type UpdateTaskRequest struct {
	Title       *string `json:"title" binding:"omitempty,min=1,max=255"`
	Description *string `json:"description" binding:"omitempty,max=2000"`
	Status      *string `json:"status" binding:"omitempty,oneof=pending in_progress completed"`
}

// TaskResponse is the public-facing shape of a Task.
type TaskResponse struct {
	ID          uuid.UUID `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// ToTaskResponse converts a persisted Task into its public representation.
func ToTaskResponse(t *Task) TaskResponse {
	return TaskResponse{
		ID:          t.ID,
		Title:       t.Title,
		Description: t.Description,
		Status:      string(t.Status),
		CreatedAt:   t.CreatedAt,
		UpdatedAt:   t.UpdatedAt,
	}
}

// ToTaskResponseList converts a slice of persisted Tasks.
func ToTaskResponseList(tasks []Task) []TaskResponse {
	out := make([]TaskResponse, 0, len(tasks))
	for i := range tasks {
		out = append(out, ToTaskResponse(&tasks[i]))
	}
	return out
}
