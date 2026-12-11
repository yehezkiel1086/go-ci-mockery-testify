# Comprehensive QA Testing in Go Backend Development & CI/CD Integration

Building a reliable Go backend requires more than writing a few unit tests and running `go test ./...` on push. In production-grade services, quality assurance spans **commit hygiene, static analysis, multi-layered testing (unit, integration, and E2E), supply-chain security, and hardened container delivery**.

This article walks through how we implemented a complete, end-to-end QA testing strategy and CI/CD pipeline in [`go-ci-mockery-testify`](https://github.com/yehezkiel1086/go-ci-mockery-testify) — a hexagonal-architecture Go REST API using Gin, GORM, PostgreSQL, Testify, and Mockery — along with real bugs and pitfalls the pipeline caught along the way.

---

## Architecture Overview

The application follows a clean Ports & Adapters (Hexagonal) layout:

- **Core Domain & Ports** (`internal/core/domain`, `internal/core/port`): Defines the `Task` entity and `TaskRepository` / `TaskService` interfaces.
- **Core Service** (`internal/core/service/task.go`): Implements business logic against `port.TaskRepository` (decoupled from PostgreSQL).
- **Storage Adapter** (`internal/adapter/storage/postgres/repository/task.go`): Implements `port.TaskRepository` using GORM + PostgreSQL.
- **HTTP Adapter** (`internal/adapter/handler/router.go`, `internal/adapter/handler/task.go`): Exposes `/api/v1/tasks` endpoints via Gin.

This separation makes it straightforward to test each layer in isolation **and** together:

```mermaid
flowchart LR
    A["0. Commit\nHusky + commitlint"] --> B["1. Source & Validation\ngofmt, go vet, golangci-lint"]
    B --> C1["2a. Unit Tests\nMockery + Testify (-race, >=70%)"]
    B --> C2["2b. Integration Tests\nRepository + Postgres 17"]
    B --> C3["2c. E2E Tests\nhttptest + Gin + Postgres 17"]
    A --> D1["3a. Secret Scan\nGitleaks"]
    A --> D2["3b. SAST\ngosec"]
    A --> D3["3c. Dependency Scan\ngovulncheck"]
    C1 & C2 & C3 & D1 & D2 & D3 --> E["4. Build & Container Scan\nStatic Binary + Docker + Trivy"]
    E -->|main branch only| F["5. Publish\nghcr.io + GitHub Artifacts"]
```

---

## Stage 0: Enforcing Conventional Commits (Local + CI)

Consistent commit history powers automated changelogs, semantic versioning, and cleaner code reviews. Even in a Go repository without a Node.js runtime dependency in production, a minimal `package.json` with **Husky** and **commitlint** provides instant local feedback:

- `package.json` & `commitlint.config.mjs`: Configures `@commitlint/cli` with `@commitlint/config-conventional`.
- `.husky/commit-msg`: Runs `npx --no -- commitlint --edit "$1"` before every local commit is finalized.
- **CI Enforcement**: Because local Git hooks can be bypassed with `--no-verify`, the `commit-lint` job in `.github/workflows/ci.yml` re-validates commit messages on every push and pull request using `wagoid/commitlint-github-action@v6` (`fetch-depth: 0`).

---

## Stage 1: Source & Static Validation

Before spinning up databases or running test suites, the `validate` job fails fast on formatting, type, or static analysis issues:

1. **Module Integrity**: `go mod verify` ensures `go.mod` and `go.sum` match cryptographically.
2. **Formatting**: `gofmt -l .` fails if any `.go` file is unformatted.
3. **Static Vet**: `go vet ./...` catches suspicious constructs and type mismatches.
4. **Linter Suite (`golangci-lint` v2)**: Configured in `.golangci.yml` with `errcheck`, `govet`, `ineffassign`, `staticcheck`, `unused`, `misspell`, and `gosec` (excluding generated `mocks/`).

### Real Catch #1: Integer Overflow (`gosec` G115)

Enabling `gosec` immediately flagged an integer overflow risk in `internal/adapter/handler/task.go`:

```go
// Before: strconv.Atoi returns int (signed); casting to uint can overflow on negative input
id, err := strconv.Atoi(idStr)
task, err := h.svc.GetTaskByID(c.Request.Context(), uint(id))

// After: ParseUint rejects negative values and bounds-checks to 32-bit unsigned
id, err := strconv.ParseUint(idStr, 10, 32)
task, err := h.svc.GetTaskByID(c.Request.Context(), uint(id))
```

### Real Catch #2: Linter Toolchain Alignment

When dependencies upgraded `go.mod` to `go 1.26.0`, pinning `golangci-lint` to `v2.1` failed because that binary was compiled with Go 1.24. Switching to `version: latest` in `golangci/golangci-lint-action@v7` resolved the toolchain mismatch.

---

## Stage 2: Multi-Layered Testing & Coverage Gates

A single test type is never enough: unit tests validate business logic quickly, integration tests verify SQL/GORM queries against a real database, and E2E tests confirm HTTP routing, JSON binding, status codes, and persistence work together.

### 2a. Unit Tests with Mockery, Testify, and `-race`

`internal/core/service/task_test.go` uses Mockery-generated mocks (`mocks.TaskRepository`) and `testify/assert` with table-driven parallel subtests (`t.Parallel()`).

In CI, we run:

```bash
go test -v -race -coverprofile=coverage-unit.out -covermode=atomic ./internal/core/service/...
```

And enforce a **70% minimum coverage gate** (currently **93.3%** statement coverage) directly in the workflow:

```bash
TOTAL_COV=$(go tool cover -func=coverage-unit.out | awk '/^total:/ {gsub("%", "", $3); print $3}')
if awk "BEGIN {exit !($TOTAL_COV < $COVERAGE_THRESHOLD)}"; then
  echo "::error::Coverage ${TOTAL_COV}% is below threshold ${COVERAGE_THRESHOLD}%"
  exit 1
fi
```

#### Real Catch #3: Data Race in Parallel Table-Driven Tests

Running with `-race` in CI uncovered a subtle data race in `TestTaskService_UpdateTask`:

```text
WARNING: DATA RACE
Write at 0x00c0000be0f8 by goroutine 21:
  service.(*TaskService).UpdateTask() -> task.go:41
Previous write at 0x00c0000be0f8 by goroutine 19:
  service.(*TaskService).UpdateTask() -> task.go:41
```

Both `Success` and `Fail_UpdateTask_InternalError` ran in parallel (`t.Parallel()`) and returned the **same shared `existingTask` pointer** from `GetTaskByID`. Because `UpdateTask` mutates `foundTask.Name` and `foundTask.Description`, two goroutines raced on the same struct in memory. Replacing the shared pointer with a `newExistingTask()` factory per subtest eliminated the race while keeping `t.Parallel()` intact.

### 2b. Integration Tests (`//go:build integration`)

To keep `go test ./...` fast and dependency-free for local development while still testing real SQL behavior in CI, integration tests use Go build tags (`//go:build integration`) in `internal/adapter/storage/postgres/repository/task_integration_test.go`.

In GitHub Actions, the `integration-tests` job boots a `postgres:17-alpine` service container with a `pg_isready` health check and runs:

```bash
go test -v -race -tags=integration -coverprofile=coverage-integration.out -covermode=atomic ./internal/adapter/storage/postgres/repository/...
```

This verifies GORM migrations, `CreateTask`, `GetTaskByID`, `GetTasks`, `UpdateTask`, and `DeleteTask` against real PostgreSQL constraints.

### 2c. End-to-End Tests (`//go:build e2e`)

`internal/adapter/handler/task_e2e_test.go` (`//go:build e2e`) wires the full application stack—`repository.NewTaskRepository` -> `service.NewTaskService` -> `handler.NewTaskHandler` -> `handler.New`—and serves it over `httptest.NewServer`.

To make `handler.Router` compatible with `httptest.NewServer` without altering production startup, we implemented `http.Handler` on `Router`:

```go
// ServeHTTP implements http.Handler so Router can be tested with httptest.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.r.ServeHTTP(w, req)
}
```

The E2E suite exercises the complete HTTP lifecycle (`POST /api/v1/tasks` -> `GET /api/v1/tasks/:id` -> `GET /api/v1/tasks` -> `PUT /api/v1/tasks/:id` -> `DELETE /api/v1/tasks/:id`) against a live `postgres:17-alpine` container.

---

## Stage 3: Security & Supply Chain Gates

All three security scanners run in parallel and gate the final build job:

1. **Secret Scanning (`secret-scan`)**: `gitleaks/gitleaks-action@v2` scans full Git history (`fetch-depth: 0`) for leaked credentials, tokens, or `.env` secrets.
2. **SAST (`sast`)**: `securego/gosec@master` runs with `-severity=high -confidence=medium ./...` to catch security anti-patterns.
3. **Dependency & Toolchain Vulnerability Scan (`dependency-scan`)**: `golang/govulncheck-action@v1` performs call-graph reachability analysis to determine whether known CVEs in dependencies or the Go standard library are actually reachable by our code.

### Real Catch #4: Reachable CVEs via `govulncheck`

On its first run, `govulncheck` flagged 10 reachable vulnerabilities across 4 third-party modules (`golang.org/x/net`, `golang.org/x/text`, `github.com/quic-go/quic-go`, and `github.com/jackc/pgx/v5`) plus 2 standard-library CVEs in `net/http/internal/http2` and `encoding/json`. Upgrading the Go modules in `go.mod` and pinning Go `1.27.5` in both `.github/workflows/ci.yml` and `Dockerfile` brought reachable vulnerabilities down to zero.

---

## Stage 4: Build, Container Scan & Artifact Publishing

The `build-and-package` job only runs after **all 7 upstream jobs** (`commit-lint`, `unit-tests`, `integration-tests`, `e2e-tests`, `secret-scan`, `sast`, `dependency-scan`) succeed:

1. **Static Production Binary**: Compiles `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -o bin/server ./cmd/http` and uploads it as a GitHub Actions artifact (`server-linux-amd64`).
2. **Minimal Distroless Container**: `Dockerfile` uses a multi-stage build (`golang:1.27.5-alpine` -> `gcr.io/distroless/static-debian12:nonroot`) running as `nonroot:nonroot` with no shell or package manager in the final image.
3. **Shift-Right Container Scan (Trivy)**: Before pushing anything to a registry, the image is loaded locally (`load: true, push: false`) and scanned with `aquasecurity/trivy-action@v0.36.0` (`severity: CRITICAL,HIGH`, `exit-code: "1"`).
4. **Conditional Registry Publish**: Only on pushes to `main` (and only after Trivy passes) does the pipeline log in to `ghcr.io` and push tagged images (`sha-<commit>` and `latest`) with GitHub Actions layer caching.

---

## Key Takeaways

- **Use `-race` from day one**: Shared test fixtures across `t.Parallel()` subtests are a classic source of flaky tests and hidden races.
- **Separate unit, integration, and E2E with Go build tags**: Developers keep sub-second `go test ./...` feedback locally, while CI exercises real PostgreSQL behavior on every PR.
- **Combine `govulncheck` with Trivy**: `govulncheck` catches reachable Go module and stdlib CVEs at the source level, while Trivy catches OS/base-image CVEs before an image ever reaches `ghcr.io`.
