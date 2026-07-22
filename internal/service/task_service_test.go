package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hassanterhana/task-management-api/internal/models"
	"github.com/hassanterhana/task-management-api/internal/repository"
	"github.com/hassanterhana/task-management-api/internal/repository/mocks"
	"github.com/hassanterhana/task-management-api/internal/service"
	"github.com/hassanterhana/task-management-api/internal/utils"
)

// capturedNotification is what fakeNotifier records for each
// NotifyTaskCreated call, so tests can assert on exactly what the service
// handed off.
type capturedNotification struct {
	taskID    uuid.UUID
	title     string
	createdAt time.Time
}

// fakeNotifier is a test double for service.TaskNotifier. It records
// calls onto a buffered channel rather than a plain slice, so tests that
// care about the async handoff can select on it with a bounded timeout
// (see TestTaskService_CreateTask_FiresNotifierWithoutBlocking) instead of
// sleeping and hoping. Tests that don't care simply never read the
// channel — the small buffer keeps that safe.
type fakeNotifier struct {
	calls chan capturedNotification
}

func newFakeNotifier() *fakeNotifier {
	return &fakeNotifier{calls: make(chan capturedNotification, 10)}
}

func (f *fakeNotifier) NotifyTaskCreated(taskID uuid.UUID, title string, createdAt time.Time) {
	f.calls <- capturedNotification{taskID: taskID, title: title, createdAt: createdAt}
}

func TestTaskService_CreateTask_DefaultsToPendingStatus(t *testing.T) {
	var created *models.Task
	taskRepo := &mocks.TaskRepository{
		CreateFunc: func(ctx context.Context, task *models.Task) error {
			created = task
			return nil
		},
	}
	svc := service.NewTaskService(taskRepo, newFakeNotifier())

	userID := uuid.New()
	task, err := svc.CreateTask(context.Background(), userID, models.CreateTaskRequest{
		Title:       "Write report",
		Description: "Quarterly report",
	})

	require.NoError(t, err)
	assert.Equal(t, models.TaskStatusPending, task.Status)
	assert.Equal(t, userID, created.UserID)
	assert.Equal(t, "Write report", created.Title)
}

func TestTaskService_CreateTask_InvalidStatus(t *testing.T) {
	taskRepo := &mocks.TaskRepository{}
	svc := service.NewTaskService(taskRepo, newFakeNotifier())

	_, err := svc.CreateTask(context.Background(), uuid.New(), models.CreateTaskRequest{
		Title:  "Write report",
		Status: "not-a-real-status",
	})

	require.Error(t, err)
	var appErr *utils.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, utils.ErrCodeValidation, appErr.Code)
}

// TestTaskService_CreateTask_FiresNotifierWithoutBlocking is the key
// regression test for the async notification requirement: it proves
// CreateTask hands the event off to the notifier and that the event
// eventually arrives, using a channel + select-with-timeout on the test
// side rather than a flaky time.Sleep.
func TestTaskService_CreateTask_FiresNotifierWithoutBlocking(t *testing.T) {
	fake := newFakeNotifier()
	taskRepo := &mocks.TaskRepository{
		CreateFunc: func(ctx context.Context, task *models.Task) error {
			return nil
		},
	}
	svc := service.NewTaskService(taskRepo, fake)

	task, err := svc.CreateTask(context.Background(), uuid.New(), models.CreateTaskRequest{
		Title: "Notify me",
	})
	require.NoError(t, err)

	select {
	case got := <-fake.calls:
		assert.Equal(t, task.ID, got.taskID)
		assert.Equal(t, "Notify me", got.title)
		assert.Equal(t, task.CreatedAt, got.createdAt)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the notifier to be called")
	}
}

// TestTaskService_CreateTask_NilNotifierDoesNotPanic guards the defensive
// nil-check in taskService.CreateTask: a service constructed without a
// notifier (e.g. a minimal test setup elsewhere, or a future call site
// that doesn't care about notifications) must still work.
func TestTaskService_CreateTask_NilNotifierDoesNotPanic(t *testing.T) {
	taskRepo := &mocks.TaskRepository{
		CreateFunc: func(ctx context.Context, task *models.Task) error {
			return nil
		},
	}
	svc := service.NewTaskService(taskRepo, nil)

	assert.NotPanics(t, func() {
		_, err := svc.CreateTask(context.Background(), uuid.New(), models.CreateTaskRequest{Title: "No notifier"})
		require.NoError(t, err)
	})
}

func TestTaskService_GetTask_NotFoundIsTranslated(t *testing.T) {
	taskRepo := &mocks.TaskRepository{
		FindByIDForUserFunc: func(ctx context.Context, id uuid.UUID, userID uuid.UUID) (*models.Task, error) {
			return nil, repository.ErrNotFound
		},
	}
	svc := service.NewTaskService(taskRepo, newFakeNotifier())

	_, err := svc.GetTask(context.Background(), uuid.New(), uuid.New())

	require.Error(t, err)
	var appErr *utils.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, utils.ErrCodeNotFound, appErr.Code)
}

// TestTaskService_GetTask_ScopesToOwningUser is the single most important
// test in this file: it asserts the service passes the *caller's* userID
// down to the repository lookup, which is what prevents user A from ever
// fetching user B's task by guessing/enumerating task IDs.
func TestTaskService_GetTask_ScopesToOwningUser(t *testing.T) {
	var capturedUserID uuid.UUID
	taskID := uuid.New()
	callerID := uuid.New()

	taskRepo := &mocks.TaskRepository{
		FindByIDForUserFunc: func(ctx context.Context, id uuid.UUID, userID uuid.UUID) (*models.Task, error) {
			capturedUserID = userID
			if id != taskID || userID != callerID {
				return nil, repository.ErrNotFound
			}
			return &models.Task{ID: taskID, UserID: userID, Title: "Mine"}, nil
		},
	}
	svc := service.NewTaskService(taskRepo, newFakeNotifier())

	task, err := svc.GetTask(context.Background(), callerID, taskID)

	require.NoError(t, err)
	assert.Equal(t, callerID, capturedUserID)
	assert.Equal(t, "Mine", task.Title)
}

func TestTaskService_UpdateTask_RequiresAtLeastOneField(t *testing.T) {
	taskRepo := &mocks.TaskRepository{}
	svc := service.NewTaskService(taskRepo, newFakeNotifier())

	_, err := svc.UpdateTask(context.Background(), uuid.New(), uuid.New(), models.UpdateTaskRequest{})

	require.Error(t, err)
	var appErr *utils.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, utils.ErrCodeValidation, appErr.Code)
}

func TestTaskService_UpdateTask_PartialUpdateAppliesOnlyProvidedFields(t *testing.T) {
	existing := &models.Task{
		ID:          uuid.New(),
		UserID:      uuid.New(),
		Title:       "Old title",
		Description: "Old description",
		Status:      models.TaskStatusPending,
	}

	var updated *models.Task
	taskRepo := &mocks.TaskRepository{
		FindByIDForUserFunc: func(ctx context.Context, id uuid.UUID, userID uuid.UUID) (*models.Task, error) {
			return existing, nil
		},
		UpdateFunc: func(ctx context.Context, task *models.Task) error {
			updated = task
			return nil
		},
	}
	svc := service.NewTaskService(taskRepo, newFakeNotifier())

	newTitle := "New title"
	result, err := svc.UpdateTask(context.Background(), existing.UserID, existing.ID, models.UpdateTaskRequest{
		Title: &newTitle,
	})

	require.NoError(t, err)
	assert.Equal(t, "New title", result.Title)
	assert.Equal(t, "Old description", result.Description)   // untouched
	assert.Equal(t, models.TaskStatusPending, result.Status) // untouched
	assert.Equal(t, "New title", updated.Title)
}

func TestTaskService_DeleteTask_NotFoundWhenNoRowsAffected(t *testing.T) {
	taskRepo := &mocks.TaskRepository{
		DeleteByIDForUserFunc: func(ctx context.Context, id uuid.UUID, userID uuid.UUID) (int64, error) {
			return 0, nil
		},
	}
	svc := service.NewTaskService(taskRepo, newFakeNotifier())

	err := svc.DeleteTask(context.Background(), uuid.New(), uuid.New())

	require.Error(t, err)
	var appErr *utils.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, utils.ErrCodeNotFound, appErr.Code)
}

func TestTaskService_DeleteTask_Success(t *testing.T) {
	taskRepo := &mocks.TaskRepository{
		DeleteByIDForUserFunc: func(ctx context.Context, id uuid.UUID, userID uuid.UUID) (int64, error) {
			return 1, nil
		},
	}
	svc := service.NewTaskService(taskRepo, newFakeNotifier())

	err := svc.DeleteTask(context.Background(), uuid.New(), uuid.New())

	require.NoError(t, err)
}

func TestTaskService_ListTasks_ClampsLimitToMax(t *testing.T) {
	var capturedFilter repository.TaskListFilter
	taskRepo := &mocks.TaskRepository{
		ListByUserFunc: func(ctx context.Context, userID uuid.UUID, filter repository.TaskListFilter) ([]models.Task, int64, error) {
			capturedFilter = filter
			return []models.Task{}, 0, nil
		},
	}
	svc := service.NewTaskService(taskRepo, newFakeNotifier())

	_, err := svc.ListTasks(context.Background(), uuid.New(), service.TaskListParams{Limit: 1000})

	require.NoError(t, err)
	assert.Equal(t, 100, capturedFilter.Limit)
}

func TestTaskService_ListTasks_PassesSearchAndSortThrough(t *testing.T) {
	var capturedFilter repository.TaskListFilter
	taskRepo := &mocks.TaskRepository{
		ListByUserFunc: func(ctx context.Context, userID uuid.UUID, filter repository.TaskListFilter) ([]models.Task, int64, error) {
			capturedFilter = filter
			return []models.Task{}, 0, nil
		},
	}
	svc := service.NewTaskService(taskRepo, newFakeNotifier())

	_, err := svc.ListTasks(context.Background(), uuid.New(), service.TaskListParams{
		Search:    "report",
		SortBy:    "title",
		SortOrder: "asc",
	})

	require.NoError(t, err)
	assert.Equal(t, "report", capturedFilter.Search)
	assert.Equal(t, "title", capturedFilter.SortBy)
	assert.Equal(t, "asc", capturedFilter.Order)
}

// TestTaskService_ListTasks_RejectsInvalidSortBy is the defense-in-depth
// check described in task_service.go's allowedSortFields comment: an
// unrecognized sort_by must fail validation here, in the service layer,
// with a client-facing 400 — not be silently swallowed and defaulted deep
// inside the repository where the client would never learn their input
// was ignored.
func TestTaskService_ListTasks_RejectsInvalidSortBy(t *testing.T) {
	taskRepo := &mocks.TaskRepository{}
	svc := service.NewTaskService(taskRepo, newFakeNotifier())

	_, err := svc.ListTasks(context.Background(), uuid.New(), service.TaskListParams{
		SortBy: "'; DROP TABLE tasks; --",
	})

	require.Error(t, err)
	var appErr *utils.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, utils.ErrCodeValidation, appErr.Code)
}

func TestTaskService_ListTasks_RejectsInvalidSortOrder(t *testing.T) {
	taskRepo := &mocks.TaskRepository{}
	svc := service.NewTaskService(taskRepo, newFakeNotifier())

	_, err := svc.ListTasks(context.Background(), uuid.New(), service.TaskListParams{
		SortOrder: "sideways",
	})

	require.Error(t, err)
	var appErr *utils.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, utils.ErrCodeValidation, appErr.Code)
}
