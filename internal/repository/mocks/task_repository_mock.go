package mocks

import (
	"context"

	"github.com/google/uuid"

	"github.com/hassanterhana/task-management-api/internal/models"
	"github.com/hassanterhana/task-management-api/internal/repository"
)

// TaskRepository is a configurable test double for repository.TaskRepository.
type TaskRepository struct {
	CreateFunc            func(ctx context.Context, task *models.Task) error
	FindByIDForUserFunc   func(ctx context.Context, id uuid.UUID, userID uuid.UUID) (*models.Task, error)
	ListByUserFunc        func(ctx context.Context, userID uuid.UUID, filter repository.TaskListFilter) ([]models.Task, int64, error)
	UpdateFunc            func(ctx context.Context, task *models.Task) error
	DeleteByIDForUserFunc func(ctx context.Context, id uuid.UUID, userID uuid.UUID) (int64, error)
}

func (m *TaskRepository) Create(ctx context.Context, task *models.Task) error {
	if m.CreateFunc != nil {
		return m.CreateFunc(ctx, task)
	}
	return nil
}

func (m *TaskRepository) FindByIDForUser(ctx context.Context, id uuid.UUID, userID uuid.UUID) (*models.Task, error) {
	if m.FindByIDForUserFunc != nil {
		return m.FindByIDForUserFunc(ctx, id, userID)
	}
	return nil, nil
}

func (m *TaskRepository) ListByUser(ctx context.Context, userID uuid.UUID, filter repository.TaskListFilter) ([]models.Task, int64, error) {
	if m.ListByUserFunc != nil {
		return m.ListByUserFunc(ctx, userID, filter)
	}
	return nil, 0, nil
}

func (m *TaskRepository) Update(ctx context.Context, task *models.Task) error {
	if m.UpdateFunc != nil {
		return m.UpdateFunc(ctx, task)
	}
	return nil
}

func (m *TaskRepository) DeleteByIDForUser(ctx context.Context, id uuid.UUID, userID uuid.UUID) (int64, error) {
	if m.DeleteByIDForUserFunc != nil {
		return m.DeleteByIDForUserFunc(ctx, id, userID)
	}
	return 0, nil
}
