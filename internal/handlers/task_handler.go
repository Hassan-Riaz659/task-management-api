package handlers

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/hassanterhana/task-management-api/internal/middleware"
	"github.com/hassanterhana/task-management-api/internal/models"
	"github.com/hassanterhana/task-management-api/internal/service"
	"github.com/hassanterhana/task-management-api/internal/utils"
)

// TaskHandler exposes the /tasks CRUD endpoints. Every method here is
// mounted behind middleware.RequireAuth, so UserIDFromContext is always
// populated; if it's ever missing that's a routing bug, not a client
// error, hence the 500 (not 401) in that branch.
type TaskHandler struct {
	taskService service.TaskService
}

// NewTaskHandler builds a TaskHandler.
func NewTaskHandler(taskService service.TaskService) *TaskHandler {
	return &TaskHandler{taskService: taskService}
}

func currentUserID(c *gin.Context) (uuid.UUID, bool) {
	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		utils.RespondError(c, utils.NewInternalError(
			errAuthContextMissing,
		))
		return uuid.Nil, false
	}
	return userID, true
}

// Create handles POST /tasks.
//
// @Summary      Create a task
// @Tags         tasks
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        request body models.CreateTaskRequest true "Task payload"
// @Success      201 {object} utils.SuccessResponse{data=models.TaskResponse}
// @Failure      400 {object} utils.ErrorResponse
// @Failure      401 {object} utils.ErrorResponse
// @Router       /tasks [post]
func (h *TaskHandler) Create(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		return
	}

	var req models.CreateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.RespondError(c, utils.NewValidationError(formatBindingError(err)))
		return
	}

	task, err := h.taskService.CreateTask(c.Request.Context(), userID, req)
	if err != nil {
		utils.RespondError(c, err)
		return
	}

	// REST convention: a 201 Created response should point at the new
	// resource's canonical URL via the Location header, so a client that
	// only cares "where did this end up" doesn't have to parse the body.
	c.Header("Location", fmt.Sprintf("/api/v1/tasks/%s", task.ID))
	utils.RespondSuccess(c, http.StatusCreated, models.ToTaskResponse(task))
}

// List handles GET /tasks. Supports optional ?status= filtering,
// ?search= full-text search over title/description, ?sort_by=&order=
// sorting, and ?limit=&offset= pagination.
//
// @Summary      List the authenticated user's tasks
// @Tags         tasks
// @Security     BearerAuth
// @Produce      json
// @Param        status   query string false "Filter by status" Enums(pending, in_progress, completed)
// @Param        search   query string false "Search title/description"
// @Param        sort_by  query string false "Sort field" Enums(created_at, updated_at, title, status)
// @Param        order    query string false "Sort direction" Enums(asc, desc)
// @Param        limit    query int    false "Page size (default 20, max 100)"
// @Param        offset   query int    false "Page offset (default 0)"
// @Success      200 {object} utils.SuccessResponse{data=[]models.TaskResponse}
// @Failure      400 {object} utils.ErrorResponse
// @Failure      401 {object} utils.ErrorResponse
// @Router       /tasks [get]
func (h *TaskHandler) List(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		return
	}

	limit, _ := strconv.Atoi(c.Query("limit"))
	offset, _ := strconv.Atoi(c.Query("offset"))

	params := service.TaskListParams{
		Status:    c.Query("status"),
		Search:    c.Query("search"),
		SortBy:    c.Query("sort_by"),
		SortOrder: c.Query("order"),
		Limit:     limit,
		Offset:    offset,
	}

	result, err := h.taskService.ListTasks(c.Request.Context(), userID, params)
	if err != nil {
		utils.RespondError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data": models.ToTaskResponseList(result.Tasks),
		"meta": gin.H{
			"total":  result.Total,
			"limit":  result.Limit,
			"offset": result.Offset,
		},
	})
}

// GetByID handles GET /tasks/:id.
//
// @Summary      Get a task by ID
// @Tags         tasks
// @Security     BearerAuth
// @Produce      json
// @Param        id path string true "Task ID (UUID)"
// @Success      200 {object} utils.SuccessResponse{data=models.TaskResponse}
// @Failure      401 {object} utils.ErrorResponse
// @Failure      404 {object} utils.ErrorResponse
// @Router       /tasks/{id} [get]
func (h *TaskHandler) GetByID(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		return
	}

	taskID, err := parseUUIDParam(c, "id")
	if err != nil {
		utils.RespondError(c, err)
		return
	}

	task, err := h.taskService.GetTask(c.Request.Context(), userID, taskID)
	if err != nil {
		utils.RespondError(c, err)
		return
	}

	utils.RespondSuccess(c, http.StatusOK, models.ToTaskResponse(task))
}

// Update handles PATCH /tasks/:id.
//
// REST convention — PATCH, not PUT: this endpoint accepts a partial
// document (any subset of title/description/status) and merges it into
// the existing resource. PUT is defined by the HTTP spec as a full
// replacement of the resource with the request body — a client using PUT
// with only {"status": "completed"} would, strictly speaking, be
// requesting that title/description be wiped out too. PATCH is the
// correct verb for "update these specific fields."
//
// @Summary      Partially update a task
// @Tags         tasks
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        id path string true "Task ID (UUID)"
// @Param        request body models.UpdateTaskRequest true "Fields to update"
// @Success      200 {object} utils.SuccessResponse{data=models.TaskResponse}
// @Failure      400 {object} utils.ErrorResponse
// @Failure      401 {object} utils.ErrorResponse
// @Failure      404 {object} utils.ErrorResponse
// @Router       /tasks/{id} [patch]
func (h *TaskHandler) Update(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		return
	}

	taskID, err := parseUUIDParam(c, "id")
	if err != nil {
		utils.RespondError(c, err)
		return
	}

	var req models.UpdateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.RespondError(c, utils.NewValidationError(formatBindingError(err)))
		return
	}

	task, err := h.taskService.UpdateTask(c.Request.Context(), userID, taskID, req)
	if err != nil {
		utils.RespondError(c, err)
		return
	}

	utils.RespondSuccess(c, http.StatusOK, models.ToTaskResponse(task))
}

// Delete handles DELETE /tasks/:id.
//
// @Summary      Delete a task
// @Tags         tasks
// @Security     BearerAuth
// @Param        id path string true "Task ID (UUID)"
// @Success      204 "No Content"
// @Failure      401 {object} utils.ErrorResponse
// @Failure      404 {object} utils.ErrorResponse
// @Router       /tasks/{id} [delete]
func (h *TaskHandler) Delete(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		return
	}

	taskID, err := parseUUIDParam(c, "id")
	if err != nil {
		utils.RespondError(c, err)
		return
	}

	if err := h.taskService.DeleteTask(c.Request.Context(), userID, taskID); err != nil {
		utils.RespondError(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}

func parseUUIDParam(c *gin.Context, name string) (uuid.UUID, error) {
	raw := c.Param(name)
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, utils.NewBadRequestError("invalid " + name + ": must be a valid UUID")
	}
	return id, nil
}
