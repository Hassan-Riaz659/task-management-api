package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/hassanterhana/task-management-api/internal/models"
)

// TaskRepository defines persistence operations for Tasks. Every method
// that reads or mutates a single task takes the owning userID and filters
// on it in the WHERE clause — this is the enforcement point that makes
// "a user can only access their own tasks" hold even if a bug elsewhere
// forgets the check, because there simply is no method here that can
// fetch a task without a userID.
type TaskRepository interface {
	Create(ctx context.Context, task *models.Task) error
	FindByIDForUser(ctx context.Context, id uuid.UUID, userID uuid.UUID) (*models.Task, error)
	ListByUser(ctx context.Context, userID uuid.UUID, filter TaskListFilter) ([]models.Task, int64, error)
	Update(ctx context.Context, task *models.Task) error
	DeleteByIDForUser(ctx context.Context, id uuid.UUID, userID uuid.UUID) (int64, error)
}

// TaskListFilter carries optional filtering/pagination/search/sort
// parameters for listing a user's tasks.
type TaskListFilter struct {
	Status TaskStatusFilter
	Search string
	SortBy string // must be a key in allowedSortColumns; validated in the service layer, defended again here
	Order  string // "asc" or "desc"
	Limit  int
	Offset int
}

// TaskStatusFilter optionally narrows a list query to a single status.
type TaskStatusFilter struct {
	Value string
	Set   bool
}

// allowedSortColumns whitelists which columns GET /tasks?sort_by= may sort
// on, mapped to the actual SQL column name.
//
// GO CONCEPT — SQL injection prevention via whitelisting, not escaping:
// filter.SortBy ultimately comes from client-controlled query string input.
// Interpolating it directly into an ORDER BY clause (e.g.
// fmt.Sprintf("%s %s", sortBy, order)) would let a client inject arbitrary
// SQL there — GORM's placeholder binding protects WHERE-clause *values*,
// but ORDER BY takes a column *identifier*, which parameterized queries
// cannot bind. The only safe fix is to never let user input reach the SQL
// string at all: map it through a fixed whitelist first, and reject
// anything that isn't an exact key in this map (done in resolveSort below,
// and redundantly again in the service layer before the request ever
// reaches here — defense in depth).
var allowedSortColumns = map[string]string{
	"created_at": "created_at",
	"updated_at": "updated_at",
	"title":      "title",
	"status":     "status",
}

func resolveSort(filter TaskListFilter) string {
	column, ok := allowedSortColumns[filter.SortBy]
	if !ok {
		column = "created_at"
	}
	direction := "DESC"
	if strings.EqualFold(filter.Order, "asc") {
		direction = "ASC"
	}
	return column + " " + direction
}

// escapeLike escapes LIKE/ILIKE's own wildcard metacharacters (% and _) in
// a user-supplied search term, so a search for e.g. "50%" or "a_b" matches
// those literal characters instead of being (mis)interpreted as a
// pattern. This is a correctness fix, not a security one — the value is
// still passed as a bound parameter either way.
func escapeLike(s string) string {
	replacer := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)
	return replacer.Replace(s)
}

type taskRepository struct {
	db *gorm.DB
}

// NewTaskRepository builds a GORM-backed TaskRepository.
func NewTaskRepository(db *gorm.DB) TaskRepository {
	return &taskRepository{db: db}
}

func (r *taskRepository) Create(ctx context.Context, task *models.Task) error {
	if err := r.db.WithContext(ctx).Create(task).Error; err != nil {
		return fmt.Errorf("task_repository: create: %w", err)
	}
	return nil
}

func (r *taskRepository) FindByIDForUser(ctx context.Context, id uuid.UUID, userID uuid.UUID) (*models.Task, error) {
	var task models.Task
	err := r.db.WithContext(ctx).
		Where("id = ? AND user_id = ?", id, userID).
		First(&task).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("task_repository: find_by_id_for_user: %w", err)
	}
	return &task, nil
}

func (r *taskRepository) ListByUser(ctx context.Context, userID uuid.UUID, filter TaskListFilter) ([]models.Task, int64, error) {
	query := r.db.WithContext(ctx).Model(&models.Task{}).Where("user_id = ?", userID)

	if filter.Status.Set {
		query = query.Where("status = ?", filter.Status.Value)
	}

	// Search matches title/description via a case-insensitive substring
	// match. The search term itself IS passed as a bound parameter (via
	// GORM's "?" placeholder) — that's safe, unlike the sort column name
	// above, because it's a value, not an identifier; the driver sends it
	// separately from the SQL text, so there's no injection vector here.
	if filter.Search != "" {
		like := "%" + escapeLike(filter.Search) + "%"
		query = query.Where("title ILIKE ? ESCAPE '\\' OR description ILIKE ? ESCAPE '\\'", like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("task_repository: count: %w", err)
	}

	var tasks []models.Task
	q := query.Order(resolveSort(filter))
	if filter.Limit > 0 {
		q = q.Limit(filter.Limit).Offset(filter.Offset)
	}
	if err := q.Find(&tasks).Error; err != nil {
		return nil, 0, fmt.Errorf("task_repository: list_by_user: %w", err)
	}

	return tasks, total, nil
}

func (r *taskRepository) Update(ctx context.Context, task *models.Task) error {
	result := r.db.WithContext(ctx).
		Model(&models.Task{}).
		Where("id = ? AND user_id = ?", task.ID, task.UserID).
		Updates(map[string]any{
			"title":       task.Title,
			"description": task.Description,
			"status":      task.Status,
		})
	if result.Error != nil {
		return fmt.Errorf("task_repository: update: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *taskRepository) DeleteByIDForUser(ctx context.Context, id uuid.UUID, userID uuid.UUID) (int64, error) {
	result := r.db.WithContext(ctx).
		Where("id = ? AND user_id = ?", id, userID).
		Delete(&models.Task{})
	if result.Error != nil {
		return 0, fmt.Errorf("task_repository: delete_by_id_for_user: %w", result.Error)
	}
	return result.RowsAffected, nil
}
