//go:build integration

package repository_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yehezkiel1086/go-rest-mockery-testify/internal/adapter/config"
	"github.com/yehezkiel1086/go-rest-mockery-testify/internal/adapter/storage/postgres"
	"github.com/yehezkiel1086/go-rest-mockery-testify/internal/adapter/storage/postgres/repository"
	"github.com/yehezkiel1086/go-rest-mockery-testify/internal/core/domain"
)

func getEnvOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func setupTestDB(t *testing.T) *postgres.DB {
	t.Helper()

	dbConf := &config.DB{
		Host:     getEnvOrDefault("DB_HOST", "localhost"),
		Port:     getEnvOrDefault("DB_PORT", "5432"),
		Name:     getEnvOrDefault("DB_NAME", "tasks_test"),
		User:     getEnvOrDefault("DB_USER", "postgres"),
		Password: getEnvOrDefault("DB_PASSWORD", "postgres"),
	}

	db, err := postgres.New(dbConf)
	require.NoError(t, err, "failed to connect to postgres for integration test")
	require.NoError(t, db.Migrate(&domain.Task{}), "failed to migrate tasks table")

	return db
}

func TestTaskRepository_Integration_CRUD(t *testing.T) {
	db := setupTestDB(t)
	repo := repository.NewTaskRepository(db)
	ctx := context.Background()

	// Create
	created, err := repo.CreateTask(ctx, &domain.Task{
		Name:        "Integration Task",
		Description: "Verify Postgres repository CRUD",
	})
	require.NoError(t, err)
	require.NotZero(t, created.ID)

	t.Cleanup(func() {
		_ = db.GetDB().Unscoped().Delete(&domain.Task{}, created.ID).Error
	})

	// Get by ID
	fetched, err := repo.GetTaskByID(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, created.Name, fetched.Name)
	require.Equal(t, domain.StatusNotCompleted, fetched.Status)

	// Get all
	tasks, err := repo.GetTasks(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, tasks)

	// Update
	_, err = repo.UpdateTask(ctx, created.ID, &domain.Task{
		Status: domain.StatusCompleted,
	})
	require.NoError(t, err)

	updated, err := repo.GetTaskByID(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, domain.StatusCompleted, updated.Status)

	// Delete
	require.NoError(t, repo.DeleteTask(ctx, created.ID))

	_, err = repo.GetTaskByID(ctx, created.ID)
	require.ErrorIs(t, err, domain.ErrInternal)
}
