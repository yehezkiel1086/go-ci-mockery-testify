//go:build e2e

package handler_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/yehezkiel1086/go-rest-mockery-testify/internal/adapter/config"
	"github.com/yehezkiel1086/go-rest-mockery-testify/internal/adapter/handler"
	"github.com/yehezkiel1086/go-rest-mockery-testify/internal/adapter/storage/postgres"
	"github.com/yehezkiel1086/go-rest-mockery-testify/internal/adapter/storage/postgres/repository"
	"github.com/yehezkiel1086/go-rest-mockery-testify/internal/core/domain"
	"github.com/yehezkiel1086/go-rest-mockery-testify/internal/core/service"
)

func getEnvOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func setupE2EServer(t *testing.T) (*httptest.Server, *postgres.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	dbConf := &config.DB{
		Host:     getEnvOrDefault("DB_HOST", "localhost"),
		Port:     getEnvOrDefault("DB_PORT", "5432"),
		Name:     getEnvOrDefault("DB_NAME", "tasks_test"),
		User:     getEnvOrDefault("DB_USER", "postgres"),
		Password: getEnvOrDefault("DB_PASSWORD", "postgres"),
	}

	db, err := postgres.New(dbConf)
	require.NoError(t, err, "failed to connect to postgres for e2e test")
	require.NoError(t, db.Migrate(&domain.Task{}), "failed to migrate tasks table")

	taskRepo := repository.NewTaskRepository(db)
	taskService := service.NewTaskService(taskRepo)
	taskHandler := handler.NewTaskHandler(taskService)
	router := handler.New(taskHandler)

	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	return srv, db
}

func TestTasksAPI_E2E_Lifecycle(t *testing.T) {
	srv, db := setupE2EServer(t)
	client := srv.Client()

	// 1. POST /api/v1/tasks
	createBody, err := json.Marshal(map[string]string{
		"name":        "E2E Task",
		"description": "End-to-end API lifecycle test",
	})
	require.NoError(t, err)

	resp, err := client.Post(srv.URL+"/api/v1/tasks", "application/json", bytes.NewReader(createBody))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	var created domain.Task
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&created))
	require.NotZero(t, created.ID)

	t.Cleanup(func() {
		_ = db.GetDB().Unscoped().Delete(&domain.Task{}, created.ID).Error
	})

	// 2. GET /api/v1/tasks/:id
	getResp, err := client.Get(fmt.Sprintf("%s/api/v1/tasks/%d", srv.URL, created.ID))
	require.NoError(t, err)
	defer getResp.Body.Close()
	require.Equal(t, http.StatusOK, getResp.StatusCode)

	var fetched domain.Task
	require.NoError(t, json.NewDecoder(getResp.Body).Decode(&fetched))
	require.Equal(t, "E2E Task", fetched.Name)

	// 3. GET /api/v1/tasks
	listResp, err := client.Get(srv.URL + "/api/v1/tasks")
	require.NoError(t, err)
	defer listResp.Body.Close()
	require.Equal(t, http.StatusOK, listResp.StatusCode)

	var list []domain.Task
	require.NoError(t, json.NewDecoder(listResp.Body).Decode(&list))
	require.NotEmpty(t, list)

	// 4. PUT /api/v1/tasks/:id
	updateBody, err := json.Marshal(map[string]string{
		"status": domain.StatusCompleted,
	})
	require.NoError(t, err)

	putReq, err := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/api/v1/tasks/%d", srv.URL, created.ID), bytes.NewReader(updateBody))
	require.NoError(t, err)
	putReq.Header.Set("Content-Type", "application/json")

	putResp, err := client.Do(putReq)
	require.NoError(t, err)
	defer putResp.Body.Close()
	require.Equal(t, http.StatusOK, putResp.StatusCode)

	// 5. DELETE /api/v1/tasks/:id
	delReq, err := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/api/v1/tasks/%d", srv.URL, created.ID), nil)
	require.NoError(t, err)

	delResp, err := client.Do(delReq)
	require.NoError(t, err)
	defer delResp.Body.Close()
	require.Equal(t, http.StatusOK, delResp.StatusCode)
}
