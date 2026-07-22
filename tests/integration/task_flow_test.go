//go:build integration

// Package integration contains black-box tests that exercise the fully
// wired HTTP API (router + real handlers + real services + real
// repositories) against an actual PostgreSQL database — no mocks anywhere
// in this file. It is gated behind the "integration" build tag (see
// Makefile's test-integration target) so `go test ./...` in CI's fast
// unit-test pass never accidentally requires a live database.
//
// Configure the target database via TEST_DATABASE_HOST/PORT/USER/
// PASSWORD/NAME (defaults match the docker-compose Postgres service).
package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	gormlogger "gorm.io/gorm/logger"

	"github.com/hassanterhana/task-management-api/internal/api"
	"github.com/hassanterhana/task-management-api/internal/auth"
	"github.com/hassanterhana/task-management-api/internal/config"
	"github.com/hassanterhana/task-management-api/internal/database"
	"github.com/hassanterhana/task-management-api/internal/handlers"
	"github.com/hassanterhana/task-management-api/internal/notifier"
	"github.com/hassanterhana/task-management-api/internal/repository"
	"github.com/hassanterhana/task-management-api/internal/service"
	"github.com/hassanterhana/task-management-api/pkg/logger"
)

func testEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// newTestServer wires up the full application (same dependency graph as
// cmd/api/main.go) against a real, freshly-migrated test database, and
// returns an httptest.Server ready to receive requests.
func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()

	dbCfg := config.DatabaseConfig{
		Host:            testEnv("TEST_DB_HOST", "localhost"),
		Port:            testEnv("TEST_DB_PORT", "5432"),
		User:            testEnv("TEST_DB_USER", "postgres"),
		Password:        testEnv("TEST_DB_PASSWORD", "postgres"),
		Name:            testEnv("TEST_DB_NAME", "task_management_test"),
		SSLMode:         "disable",
		MaxOpenConns:    10,
		MaxIdleConns:    10,
		ConnMaxLifetime: 5 * time.Minute,
	}

	db, err := database.Connect(dbCfg, gormlogger.Silent)
	require.NoError(t, err, "failed to connect to test database — is Postgres running and reachable?")

	require.NoError(t, db.Exec("DROP TABLE IF EXISTS tasks").Error)
	require.NoError(t, db.Exec("DROP TABLE IF EXISTS users").Error)
	require.NoError(t, database.AutoMigrate(db))

	tokenManager := auth.NewJWTManager("integration-test-secret-value", time.Hour, "integration-tests")

	// Wire up the real background notification worker too, exactly as
	// cmd/api/main.go does — this is a black-box test of the fully wired
	// application, so the goroutine/channel/worker pipeline runs for
	// real here, not mocked out.
	workerCtx, cancelWorker := context.WithCancel(context.Background())
	taskNotifier := notifier.NewTaskNotifier(logger.NewNop().Zap(), 100, 2*time.Second)
	go taskNotifier.Run(workerCtx)
	t.Cleanup(func() {
		cancelWorker()
		_ = taskNotifier.WaitWorkerDone(context.Background())
	})

	userRepo := repository.NewUserRepository(db)
	taskRepo := repository.NewTaskRepository(db)

	authService := service.NewAuthService(userRepo, tokenManager, 3600)
	taskService := service.NewTaskService(taskRepo, taskNotifier)

	router := api.NewRouter(api.Dependencies{
		Logger:         logger.NewNop().Zap(),
		TokenManager:   tokenManager,
		AllowedOrigins: []string{"*"},
		RequestTimeout: 10 * time.Second,
		AuthHandler:    handlers.NewAuthHandler(authService),
		TaskHandler:    handlers.NewTaskHandler(taskService),
		HealthHandler:  handlers.NewHealthHandler(db),
	})

	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server
}

func doJSON(t *testing.T, method, url, token string, payload any) *http.Response {
	t.Helper()

	var body *bytes.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		require.NoError(t, err)
		body = bytes.NewReader(b)
	} else {
		body = bytes.NewReader(nil)
	}

	req, err := http.NewRequest(method, url, body)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	return resp
}

func decode(t *testing.T, resp *http.Response, out any) {
	t.Helper()
	defer resp.Body.Close()
	require.NoError(t, json.NewDecoder(resp.Body).Decode(out))
}

func registerAndLogin(t *testing.T, baseURL, email string) string {
	t.Helper()

	resp := doJSON(t, http.MethodPost, baseURL+"/api/v1/register", "", map[string]string{
		"email":    email,
		"password": "supersecret123",
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	var body struct {
		Data struct {
			AccessToken string `json:"access_token"`
		} `json:"data"`
	}
	decode(t, resp, &body)
	require.NotEmpty(t, body.Data.AccessToken)
	return body.Data.AccessToken
}

func TestIntegration_FullTaskLifecycle(t *testing.T) {
	server := newTestServer(t)

	token := registerAndLogin(t, server.URL, fmt.Sprintf("lifecycle-%d@example.com", time.Now().UnixNano()))

	// Create
	createResp := doJSON(t, http.MethodPost, server.URL+"/api/v1/tasks", token, map[string]string{
		"title":       "Write integration tests",
		"description": "Cover the full CRUD lifecycle",
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)

	var created struct {
		Data struct {
			ID     string `json:"id"`
			Title  string `json:"title"`
			Status string `json:"status"`
		} `json:"data"`
	}
	decode(t, createResp, &created)
	require.Equal(t, "pending", created.Data.Status)
	taskID := created.Data.ID

	// Get by ID
	getResp := doJSON(t, http.MethodGet, server.URL+"/api/v1/tasks/"+taskID, token, nil)
	require.Equal(t, http.StatusOK, getResp.StatusCode)

	// List
	listResp := doJSON(t, http.MethodGet, server.URL+"/api/v1/tasks", token, nil)
	require.Equal(t, http.StatusOK, listResp.StatusCode)
	var list struct {
		Data []map[string]any `json:"data"`
	}
	decode(t, listResp, &list)
	require.Len(t, list.Data, 1)

	// Update
	updateResp := doJSON(t, http.MethodPatch, server.URL+"/api/v1/tasks/"+taskID, token, map[string]string{
		"status": "in_progress",
	})
	require.Equal(t, http.StatusOK, updateResp.StatusCode)
	var updated struct {
		Data struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	decode(t, updateResp, &updated)
	require.Equal(t, "in_progress", updated.Data.Status)

	// Delete
	deleteResp := doJSON(t, http.MethodDelete, server.URL+"/api/v1/tasks/"+taskID, token, nil)
	require.Equal(t, http.StatusNoContent, deleteResp.StatusCode)

	// Confirm it's gone
	getAfterDeleteResp := doJSON(t, http.MethodGet, server.URL+"/api/v1/tasks/"+taskID, token, nil)
	require.Equal(t, http.StatusNotFound, getAfterDeleteResp.StatusCode)
}

// TestIntegration_UsersCannotAccessEachOthersTasks is the critical
// security regression test for this whole API: it proves, end-to-end
// through real HTTP + real JWTs + a real database, that user B gets a 404
// (not the task, not a 403 confirming it exists) when trying to read,
// update, or delete a task created by user A.
func TestIntegration_UsersCannotAccessEachOthersTasks(t *testing.T) {
	server := newTestServer(t)
	suffix := time.Now().UnixNano()

	tokenA := registerAndLogin(t, server.URL, fmt.Sprintf("user-a-%d@example.com", suffix))
	tokenB := registerAndLogin(t, server.URL, fmt.Sprintf("user-b-%d@example.com", suffix))

	createResp := doJSON(t, http.MethodPost, server.URL+"/api/v1/tasks", tokenA, map[string]string{
		"title": "User A's private task",
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	decode(t, createResp, &created)
	taskID := created.Data.ID

	// User B must not be able to read it.
	getResp := doJSON(t, http.MethodGet, server.URL+"/api/v1/tasks/"+taskID, tokenB, nil)
	require.Equal(t, http.StatusNotFound, getResp.StatusCode)

	// User B must not be able to update it.
	updateResp := doJSON(t, http.MethodPatch, server.URL+"/api/v1/tasks/"+taskID, tokenB, map[string]string{
		"title": "hijacked",
	})
	require.Equal(t, http.StatusNotFound, updateResp.StatusCode)

	// User B must not be able to delete it.
	deleteResp := doJSON(t, http.MethodDelete, server.URL+"/api/v1/tasks/"+taskID, tokenB, nil)
	require.Equal(t, http.StatusNotFound, deleteResp.StatusCode)

	// User B's task list must not include it.
	listResp := doJSON(t, http.MethodGet, server.URL+"/api/v1/tasks", tokenB, nil)
	require.Equal(t, http.StatusOK, listResp.StatusCode)
	var list struct {
		Data []map[string]any `json:"data"`
	}
	decode(t, listResp, &list)
	require.Empty(t, list.Data)

	// User A can still access their own task, proving the 404s above were
	// ownership checks, not the task being broken/missing.
	ownGetResp := doJSON(t, http.MethodGet, server.URL+"/api/v1/tasks/"+taskID, tokenA, nil)
	require.Equal(t, http.StatusOK, ownGetResp.StatusCode)
}

func TestIntegration_ProtectedRouteRejectsMissingToken(t *testing.T) {
	server := newTestServer(t)

	resp := doJSON(t, http.MethodGet, server.URL+"/api/v1/tasks", "", nil)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}

func TestIntegration_DuplicateRegistrationIsRejected(t *testing.T) {
	server := newTestServer(t)
	email := fmt.Sprintf("dup-%d@example.com", time.Now().UnixNano())

	first := doJSON(t, http.MethodPost, server.URL+"/api/v1/register", "", map[string]string{
		"email":    email,
		"password": "supersecret123",
	})
	require.Equal(t, http.StatusCreated, first.StatusCode)

	second := doJSON(t, http.MethodPost, server.URL+"/api/v1/register", "", map[string]string{
		"email":    email,
		"password": "anotherpassword123",
	})
	require.Equal(t, http.StatusConflict, second.StatusCode)
}
