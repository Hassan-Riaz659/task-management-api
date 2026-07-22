package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hassanterhana/task-management-api/internal/models"
	"github.com/hassanterhana/task-management-api/internal/repository"
	"github.com/hassanterhana/task-management-api/internal/utils"
)

// defaultPageLimit / maxPageLimit bound list queries so a client can't
// force the service to load an unbounded number of rows.
const (
	defaultPageLimit = 20
	maxPageLimit     = 100
)

// TaskListParams carries the (already-parsed, still-untrusted) query
// parameters for GET /tasks.
type TaskListParams struct {
	Status    string
	Search    string
	SortBy    string
	SortOrder string
	Limit     int
	Offset    int
}

// allowedSortFields mirrors repository.allowedSortColumns. It's duplicated
// (rather than imported and reused as the single source of truth) so the
// service layer can reject an invalid sort_by with a clear 400
// VALIDATION_ERROR before the request ever reaches the repository — the
// repository's own whitelist in resolveSort is a silent fallback-to-default
// meant as a last line of defense, not a way to communicate client
// mistakes back to the client.
var allowedSortFields = map[string]bool{
	"created_at": true,
	"updated_at": true,
	"title":      true,
	"status":     true,
}

// TaskListResult wraps a page of tasks together with the total count
// matching the filter and the actually-applied Limit/Offset (post
// defaulting/clamping), so handlers can build accurate pagination
// metadata instead of echoing back the client's raw, unresolved request.
type TaskListResult struct {
	Tasks  []models.Task
	Total  int64
	Limit  int
	Offset int
}

// TaskNotifier is the dependency the service uses to fire an asynchronous
// "task created" notification. It is declared here, at the point of use,
// rather than imported concretely from internal/notifier — the service
// layer only needs to know "something can be told a task was created",
// not how (this is the same dependency-inversion shape as
// repository.TaskRepository: depend on an interface, inject a concrete
// implementation from main.go). *notifier.TaskNotifier satisfies this
// interface, and a test fake can too, with no import of internal/notifier
// needed in tests at all.
type TaskNotifier interface {
	NotifyTaskCreated(taskID uuid.UUID, title string, createdAt time.Time)
}

// TaskService defines the business operations for managing tasks. Every
// method is scoped to a userID — enforced again here, on top of the
// repository-layer scoping — so ownership is checked at two independent
// layers rather than relying on a single point of failure.
type TaskService interface {
	CreateTask(ctx context.Context, userID uuid.UUID, req models.CreateTaskRequest) (*models.Task, error)
	GetTask(ctx context.Context, userID uuid.UUID, taskID uuid.UUID) (*models.Task, error)
	ListTasks(ctx context.Context, userID uuid.UUID, params TaskListParams) (*TaskListResult, error)
	UpdateTask(ctx context.Context, userID uuid.UUID, taskID uuid.UUID, req models.UpdateTaskRequest) (*models.Task, error)
	DeleteTask(ctx context.Context, userID uuid.UUID, taskID uuid.UUID) error
}

type taskService struct {
	taskRepo repository.TaskRepository
	notifier TaskNotifier
}

// NewTaskService builds a TaskService.
func NewTaskService(taskRepo repository.TaskRepository, notifier TaskNotifier) TaskService {
	return &taskService{taskRepo: taskRepo, notifier: notifier}
}

// CreateTask persists a new task and then — importantly — returns to its
// caller (and from there, the HTTP handler, and from there, the client)
// without waiting for the "task created" notification to be delivered.
//
// GO CONCEPT — context propagation:
// ctx here is the *request's* context, threaded all the way down from
// Gin (c.Request.Context()) through this method into s.taskRepo.Create.
// That's the correct use of a request context: if the client disconnects
// or the request times out while the INSERT is still running, ctx being
// cancelled lets the database driver abort that query instead of the
// server doing pointless work for a client that already left. This is
// exactly why every repository method in this codebase takes a ctx as
// its first parameter and passes it to GORM via .WithContext(ctx).
//
// Notice what ctx is deliberately NOT used for: the notifier call below.
// See TaskNotifier.NotifyTaskCreated's doc comment for why reusing the
// request context there would be a bug, not just unnecessary.
func (s *taskService) CreateTask(ctx context.Context, userID uuid.UUID, req models.CreateTaskRequest) (*models.Task, error) {
	status := models.TaskStatus(req.Status)
	if status == "" {
		status = models.TaskStatusPending
	}
	if !status.IsValid() {
		return nil, utils.NewValidationError("status must be one of: pending, in_progress, completed")
	}

	task := &models.Task{
		UserID:      userID,
		Title:       req.Title,
		Description: req.Description,
		Status:      status,
	}

	if err := s.taskRepo.Create(ctx, task); err != nil {
		return nil, utils.NewInternalError(err)
	}

	// GO CONCEPT — goroutine, launched here, not in the HTTP handler:
	// "task created" is a business event, not an HTTP concern, so it
	// belongs in the service layer that owns the business rule — the same
	// notification would fire whether this task was created via this
	// REST API, a future gRPC endpoint, or a CLI import tool. The actual
	// goroutine is launched *inside* NotifyTaskCreated (internal/notifier);
	// from this call site it simply looks like a fire-and-forget method
	// call that returns immediately, which is exactly the point — nothing
	// here waits for it, so this request is never slowed down by the
	// notification pipeline.
	if s.notifier != nil {
		s.notifier.NotifyTaskCreated(task.ID, task.Title, task.CreatedAt)
	}

	return task, nil
}

func (s *taskService) GetTask(ctx context.Context, userID uuid.UUID, taskID uuid.UUID) (*models.Task, error) {
	task, err := s.taskRepo.FindByIDForUser(ctx, taskID, userID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, utils.NewNotFoundError("task not found")
		}
		return nil, utils.NewInternalError(err)
	}
	return task, nil
}

func (s *taskService) ListTasks(ctx context.Context, userID uuid.UUID, params TaskListParams) (*TaskListResult, error) {
	limit := params.Limit
	if limit <= 0 {
		limit = defaultPageLimit
	}
	if limit > maxPageLimit {
		limit = maxPageLimit
	}
	offset := params.Offset
	if offset < 0 {
		offset = 0
	}

	filter := repository.TaskListFilter{
		Limit:  limit,
		Offset: offset,
		Search: params.Search,
	}

	if params.Status != "" {
		status := models.TaskStatus(params.Status)
		if !status.IsValid() {
			return nil, utils.NewValidationError("status must be one of: pending, in_progress, completed")
		}
		filter.Status = repository.TaskStatusFilter{Value: params.Status, Set: true}
	}

	if params.SortBy != "" {
		if !allowedSortFields[params.SortBy] {
			return nil, utils.NewValidationError("sort_by must be one of: created_at, updated_at, title, status")
		}
		filter.SortBy = params.SortBy
	}
	if params.SortOrder != "" && !strings.EqualFold(params.SortOrder, "asc") && !strings.EqualFold(params.SortOrder, "desc") {
		return nil, utils.NewValidationError("order must be either 'asc' or 'desc'")
	}
	filter.Order = params.SortOrder

	tasks, total, err := s.taskRepo.ListByUser(ctx, userID, filter)
	if err != nil {
		return nil, utils.NewInternalError(err)
	}

	return &TaskListResult{Tasks: tasks, Total: total, Limit: limit, Offset: offset}, nil
}

func (s *taskService) UpdateTask(ctx context.Context, userID uuid.UUID, taskID uuid.UUID, req models.UpdateTaskRequest) (*models.Task, error) {
	if req.Title == nil && req.Description == nil && req.Status == nil {
		return nil, utils.NewValidationError("at least one field (title, description, status) must be provided")
	}

	task, err := s.taskRepo.FindByIDForUser(ctx, taskID, userID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, utils.NewNotFoundError("task not found")
		}
		return nil, utils.NewInternalError(err)
	}

	if req.Title != nil {
		task.Title = *req.Title
	}
	if req.Description != nil {
		task.Description = *req.Description
	}
	if req.Status != nil {
		status := models.TaskStatus(*req.Status)
		if !status.IsValid() {
			return nil, utils.NewValidationError("status must be one of: pending, in_progress, completed")
		}
		task.Status = status
	}

	if err := s.taskRepo.Update(ctx, task); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, utils.NewNotFoundError("task not found")
		}
		return nil, utils.NewInternalError(err)
	}

	return task, nil
}

func (s *taskService) DeleteTask(ctx context.Context, userID uuid.UUID, taskID uuid.UUID) error {
	rowsAffected, err := s.taskRepo.DeleteByIDForUser(ctx, taskID, userID)
	if err != nil {
		return utils.NewInternalError(err)
	}
	if rowsAffected == 0 {
		return utils.NewNotFoundError("task not found")
	}
	return nil
}
