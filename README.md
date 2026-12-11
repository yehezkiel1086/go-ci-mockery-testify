# Go Rest Mockery Testify

This project demonstrates how to write effective unit tests in Go, specifically focusing on the service layer. It showcases the integration of several powerful libraries to create clean, maintainable, and robust tests following the **AAA (Arrange, Act, Assert)** pattern.

## Tools & Libraries

*   **Mockery:** Automatically generates mock implementations for interfaces, allowing us to isolate the unit under test (the Service) from its dependencies (the Repository).
*   **GoFakeIt:** Generates random, realistic data for test inputs. This prevents tests from relying on hardcoded values and ensures better coverage.
*   **Testify:** Provides the `assert` package for writing fluent and readable assertions.
*   **Go Standard Library:** Uses the built-in `testing` package for running tests.

## Methodology: AAA (Arrange, Act, Assert)

The tests in `internal/core/service/task_test.go` are structured using the AAA pattern:

1.  **Arrange:** Prepare the inputs, expected outputs, and configure the mock behaviors.
2.  **Act:** Execute the function being tested.
3.  **Assert:** Verify the results match expectations and ensure mocks were called correctly.

### Example from `task_test.go`

Here is a simplified view of how the `CreateTask` test is structured:

```go
func TestTaskService_CreateTask(t *testing.T) {
    // ... setup ...

    t.Run("Success", func(t *testing.T) {
        // ARRANGE
        taskRepo := mocks.NewTaskRepository(t)
        taskRepo.On("CreateTask", ctx, taskInput).Return(taskOutput, nil)
        
        taskService := service.NewTaskService(taskRepo)

        // ACT
        task, err := taskService.CreateTask(ctx, taskInput)

        // ASSERT
        assert.Nil(t, err)
        assert.Equal(t, taskOutput, task)
    })
}
```

## Running Tests

### Unit Tests (with Race Detector & Coverage)

```bash
go test -v -race -cover ./internal/core/service/...
```

### Integration Tests (PostgreSQL)

Requires a running PostgreSQL instance (configured via `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASSWORD`, `DB_NAME`; defaults to `localhost:5432`, `postgres/postgres`, `tasks_test`):

```bash
go test -v -race -tags=integration ./internal/adapter/storage/postgres/repository/...
```

### End-to-End (E2E) Tests (PostgreSQL + HTTP API)

```bash
go test -v -race -tags=e2e ./internal/adapter/handler/...
```

## Commit Convention (Husky + Commitlint)

This repository enforces [Conventional Commits](https://www.conventionalcommits.org/) locally via Husky (`.husky/commit-msg`) and in CI (`commit-lint` job):

```bash
npm install
```

Examples: `feat(handler): add task filter`, `fix(service): handle nil task`, `ci: update workflow`.

## CI/CD Pipeline

The GitHub Actions workflow in [`.github/workflows/ci.yml`](.github/workflows/ci.yml) implements 5 automated quality and delivery stages:

1. **Commit Lint**: Validates Conventional Commits (`wagoid/commitlint-github-action`).
2. **Source & Validation**: Runs `go mod verify`, `gofmt -l .`, `go vet ./...`, and `golangci-lint` (`.golangci.yml`).
3. **Testing & Quality**:
   - Unit tests (`-race`) with a **70% minimum coverage gate** (`internal/core/service/...`).
   - Integration tests (`-tags=integration`) against a `postgres:17-alpine` service container.
   - E2E HTTP lifecycle tests (`-tags=e2e`) against a `postgres:17-alpine` service container.
4. **Security & Supply Chain**:
   - **Secret Scan**: `gitleaks/gitleaks-action`
   - **SAST**: `securego/gosec`
   - **Dependency Scan**: `golang/govulncheck-action`
   - **Container Scan**: `aquasecurity/trivy-action` (fails on `CRITICAL`/`HIGH`)
5. **Build & Package**: Builds a static Linux binary (`server-linux-amd64` artifact), packages a multi-stage distroless image (`Dockerfile`), and pushes to `ghcr.io` on pushes to `main`.

## Documentation

For a detailed deep-dive into the QA testing architecture, CI/CD pipeline design, and real issues caught by the pipeline (such as `-race` data races, `gosec` G115, and `govulncheck` CVEs), see [docs/comprehensive-qa-testing-go-cicd.md](docs/comprehensive-qa-testing-go-cicd.md).
