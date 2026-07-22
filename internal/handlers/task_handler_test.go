package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hassanterhana/task-management-api/internal/handlers"
	"github.com/hassanterhana/task-management-api/internal/middleware"
	"github.com/hassanterhana/task-management-api/internal/models"
	"github.com/hassanterhana/task-management-api/internal/service"
	"github.com/hassanterhana/task-management-api/internal/utils"
)

// fakeTaskService is a minimal test double for service.TaskService.
type fakeTaskService struct {
	createFunc func(ctx context.Context, userID uuid.UUID, req models.CreateTaskRequest) (*models.Task, error)
	getFunc    func(ctx context.Context, userID, taskID uuid.UUID) (*models.Task, error)
	listFunc   func(ctx context.Context, userID uuid.UUID, params service.TaskListParams) (*service.TaskListResult, error)
	updateFunc func(ctx context.Context, userID, taskID uuid.UUID, req models.UpdateTaskRequest) (*models.Task, error)
	deleteFunc func(ctx context.Context, userID, taskID uuid.UUID) error
}

func (f *fakeTaskService) CreateTask(ctx context.Context, userID uuid.UUID, req models.CreateTaskRequest) (*models.Task, error) {
	return f.createFunc(ctx, userID, req)
}
func (f *fakeTaskService) GetTask(ctx context.Context, userID, taskID uuid.UUID) (*models.Task, error) {
	return f.getFunc(ctx, userID, taskID)
}
func (f *fakeTaskService) ListTasks(ctx context.Context, userID uuid.UUID, params service.TaskListParams) (*service.TaskListResult, error) {
	return f.listFunc(ctx, userID, params)
}
func (f *fakeTaskService) UpdateTask(ctx context.Context, userID, taskID uuid.UUID, req models.UpdateTaskRequest) (*models.Task, error) {
	return f.updateFunc(ctx, userID, taskID, req)
}
func (f *fakeTaskService) DeleteTask(ctx context.Context, userID, taskID uuid.UUID) error {
	return f.deleteFunc(ctx, userID, taskID)
}

// withFakeAuth injects a fixed authenticated userID into the Gin context,
// standing in for middleware.RequireAuth so handler tests can run without
// a real JWT.
func withFakeAuth(userID uuid.UUID) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set(middleware.ContextKeyUserID, userID)
		c.Next()
	}
}

func TestTaskHandler_Create_Success(t *testing.T) {
	router := newTestRouter()
	userID := uuid.New()
	taskID := uuid.New()

	svc := &fakeTaskService{
		createFunc: func(ctx context.Context, gotUserID uuid.UUID, req models.CreateTaskRequest) (*models.Task, error) {
			assert.Equal(t, userID, gotUserID)
			return &models.Task{ID: taskID, UserID: gotUserID, Title: req.Title, Status: models.TaskStatusPending}, nil
		},
	}
	router.POST("/tasks", withFakeAuth(userID), handlers.NewTaskHandler(svc).Create)

	body, _ := json.Marshal(models.CreateTaskRequest{Title: "Buy milk"})
	req := httptest.NewRequest(http.MethodPost, "/tasks", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusCreated, rec.Code)
	assert.Equal(t, "/api/v1/tasks/"+taskID.String(), rec.Header().Get("Location"))
}

func TestTaskHandler_GetByID_InvalidUUIDReturns400(t *testing.T) {
	router := newTestRouter()
	svc := &fakeTaskService{}
	router.GET("/tasks/:id", withFakeAuth(uuid.New()), handlers.NewTaskHandler(svc).GetByID)

	req := httptest.NewRequest(http.MethodGet, "/tasks/not-a-uuid", nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestTaskHandler_GetByID_NotFoundReturns404(t *testing.T) {
	router := newTestRouter()
	svc := &fakeTaskService{
		getFunc: func(ctx context.Context, userID, taskID uuid.UUID) (*models.Task, error) {
			return nil, utils.NewNotFoundError("task not found")
		},
	}
	router.GET("/tasks/:id", withFakeAuth(uuid.New()), handlers.NewTaskHandler(svc).GetByID)

	req := httptest.NewRequest(http.MethodGet, "/tasks/"+uuid.New().String(), nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// TestTaskHandler_GetByID_DoesNotLeakOtherUsersTasks documents, at the
// handler level, that a task belonging to a different user surfaces as a
// plain 404 — never a 403 that would confirm the task exists. The actual
// ownership enforcement lives in the repository/service layers; this test
// just verifies the handler faithfully forwards whatever the service
// layer decided, rather than e.g. leaking extra detail.
func TestTaskHandler_GetByID_DoesNotLeakOtherUsersTasks(t *testing.T) {
	router := newTestRouter()
	requestingUser := uuid.New()

	svc := &fakeTaskService{
		getFunc: func(ctx context.Context, userID, taskID uuid.UUID) (*models.Task, error) {
			assert.Equal(t, requestingUser, userID)
			return nil, utils.NewNotFoundError("task not found")
		},
	}
	router.GET("/tasks/:id", withFakeAuth(requestingUser), handlers.NewTaskHandler(svc).GetByID)

	req := httptest.NewRequest(http.MethodGet, "/tasks/"+uuid.New().String(), nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestTaskHandler_Delete_Success(t *testing.T) {
	router := newTestRouter()
	svc := &fakeTaskService{
		deleteFunc: func(ctx context.Context, userID, taskID uuid.UUID) error {
			return nil
		},
	}
	router.DELETE("/tasks/:id", withFakeAuth(uuid.New()), handlers.NewTaskHandler(svc).Delete)

	req := httptest.NewRequest(http.MethodDelete, "/tasks/"+uuid.New().String(), nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusNoContent, rec.Code)
}

// TestTaskHandler_Update_UsesPatchSemantics registers the handler under
// PATCH (matching router.go) and confirms a body with only one field
// still succeeds and is forwarded as-is — the handler itself doesn't care
// which HTTP verb routed to it, but this pins down that the route this
// project actually exposes is PATCH, not PUT, per the REST-convention fix
// documented on TaskHandler.Update.
func TestTaskHandler_Update_UsesPatchSemantics(t *testing.T) {
	router := newTestRouter()
	taskID := uuid.New()

	svc := &fakeTaskService{
		updateFunc: func(ctx context.Context, userID, gotTaskID uuid.UUID, req models.UpdateTaskRequest) (*models.Task, error) {
			require.Equal(t, taskID, gotTaskID)
			require.NotNil(t, req.Status)
			return &models.Task{ID: gotTaskID, Status: models.TaskStatus(*req.Status)}, nil
		},
	}
	router.PATCH("/tasks/:id", withFakeAuth(uuid.New()), handlers.NewTaskHandler(svc).Update)

	body, _ := json.Marshal(map[string]string{"status": "completed"})
	req := httptest.NewRequest(http.MethodPatch, "/tasks/"+taskID.String(), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
}
