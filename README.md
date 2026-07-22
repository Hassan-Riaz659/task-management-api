# Task Management API

A clean, production-style REST API for managing tasks, built with Go, Gin,
PostgreSQL and GORM. This project was built as a portfolio piece to
demonstrate professional Go backend engineering practices: clean/layered
architecture, the repository pattern, JWT authentication, dependency
injection via explicit wiring, structured logging, Docker packaging, and
both unit and integration tests.

## Features

- User registration and login with bcrypt password hashing
- JWT (HS256) authentication protecting private routes
- Full CRUD on tasks (create, list, get, partially update via `PATCH`, delete)
- Filtering, full-text-ish search, sorting, and clamped pagination on
  `GET /tasks` (`?status=`, `?search=`, `?sort_by=`, `?order=`, `?limit=`,
  `?offset=`), with a SQL-injection-safe column whitelist behind the sort
  parameter (see [`docs/architecture.md`](docs/architecture.md#sql-injection-prevention))
- Tasks are strictly scoped to their owner — enforced independently at
  both the service layer and the repository layer
- Per-client-IP rate limiting (token bucket), with a stricter profile on
  `/register`/`/login`
- Security response headers (nosniff, frame-deny, referrer-policy, HSTS,
  permissions-policy) and explicit trusted-proxy configuration for
  IP-based decisions
- Per-request timeout, applied without the response-writer race a naive
  goroutine-based implementation would introduce
- Structured JSON logging (zap), request IDs, panic recovery
- Config via environment variables with fail-fast validation
- Dockerized with a multi-stage build; `docker compose up` brings up
  Postgres, runs migrations, and starts the API with zero manual steps
- Versioned SQL migrations, applied automatically by a dedicated
  `migrate` service in docker-compose (GORM AutoMigrate covers plain
  `go run` local dev instead — see [Getting started](#getting-started))
- Liveness/readiness health endpoints (`/health/live`, `/health/ready`)
  wired into the Docker image's `HEALTHCHECK` and compose's service
  dependency graph
- Interactive Swagger UI at `/docs` (spec embedded in the binary — no
  extra files or build step)
- Unit tests (mocked repositories) and real integration tests (real
  PostgreSQL, real HTTP, real JWTs), all passing under Go's race detector
- Asynchronous "task created" notifications via a goroutine + channel +
  background worker pipeline, with proper context handling and graceful
  shutdown (see [Concurrency pipeline](#concurrency-pipeline-goroutines-channels-worker-context) below)

## Tech stack

| Concern            | Choice                                  |
|--------------------|------------------------------------------|
| Language            | Go 1.24+                                 |
| HTTP framework       | [Gin](https://github.com/gin-gonic/gin) |
| ORM                  | [GORM](https://gorm.io) + PostgreSQL driver |
| Auth                 | JWT ([golang-jwt/jwt/v5](https://github.com/golang-jwt/jwt)), bcrypt |
| Logging              | [zap](https://github.com/uber-go/zap)   |
| Validation            | go-playground/validator (via Gin binding tags) |
| Containerization      | Docker, docker-compose                  |
| Testing               | Go's standard `testing` package, [testify](https://github.com/stretchr/testify) |

## Architecture

This project follows a layered / clean architecture: HTTP handlers never
talk to the database directly, and business rules never know that Gin or
GORM exist. Each layer depends only on the layer below it through an
interface, which is what makes the service layer unit-testable without a
real database and makes any individual piece (the HTTP framework, the ORM,
the JWT library) swappable without touching the others.

```
Request → middleware → handlers → services → repositories → database
          (cross-cutting)  (HTTP)   (business rules)  (persistence)
```

### Folder structure

```
cmd/
  api/                  Entry point (main.go) — wires everything together
internal/
  api/                  Route registration (maps URLs to handlers + middleware)
  auth/                 JWT issuance/validation, bcrypt password hashing
  config/                Environment variable loading & validation
  database/              GORM/PostgreSQL connection lifecycle, health checks
  handlers/               HTTP layer: parse requests, call services, shape responses
  middleware/             Cross-cutting HTTP concerns: auth, logging, recovery, CORS,
                          rate limiting, security headers, request timeout
  models/                 GORM entities (User, Task) + request/response DTOs
  notifier/               Goroutine + channel + background worker: async "task created" notifications
  repository/             Data-access layer: interfaces + GORM implementations
  repository/mocks/       Hand-written test doubles for the repository interfaces
  service/                 Business logic: validation rules, ownership checks
  utils/                   Shared helpers: typed AppError, HTTP response envelopes
  docs/                    OpenAPI spec + Swagger UI page, embedded into the binary and served live at GET /docs
pkg/
  logger/                  Reusable zap logging wrapper (generic enough to lift into another project)
migrations/                Versioned, reversible SQL migrations (up/down pairs), applied automatically by the `migrate` service in docker-compose.yml
tests/
  integration/             Full black-box HTTP tests against a real database
docs/
  API.md                   Human-readable endpoint reference
  architecture.md          System/request-lifecycle diagrams + why each improvement was made
  sequence-diagram.md      Sequence diagrams: task creation, login, graceful shutdown
  er-diagram.md            Entity-relationship diagram
  performance-optimizations.md  What's optimized already, and what's deliberately deferred (and why)
  future-improvements.md  Prioritized backlog of what would come next
```

### Why each folder exists

**cmd/api** is the only place `main()` lives. It reads config, opens the
database, constructs repositories → services → handlers in that order
(dependency injection by hand, no framework/magic), registers routes, and
runs the HTTP server with graceful shutdown. It contains no business
logic — if a change belongs here beyond wiring, it belongs in
`internal/service` instead.

**internal/** is enforced by the Go compiler: nothing outside this module
can import it. Everything under it is this application's private
implementation, as opposed to `pkg/`, which is safe for another project to
reuse unchanged.

- **api/** keeps the full route table in one readable place, separate from
  `main.go`'s dependency wiring.
- **handlers/** is the HTTP layer only: parse the request, call a service,
  translate the result into a status code and JSON body. Zero business
  logic — swap Gin for another framework and only this folder changes.
- **middleware/** holds cross-cutting concerns — JWT verification, request
  logging, panic recovery, CORS, per-IP rate limiting, security headers,
  request timeout — that wrap requests, as opposed to endpoint-specific
  logic.
- **models/** is the shared vocabulary every layer speaks: GORM entities
  plus separate request/response DTOs (so validation tags and API shape
  are decoupled from how data happens to be stored).
- **repository/** is the only place that talks to the database. Every
  interface method that touches a single task takes the owning `userID`
  and filters on it directly in the query — that is the actual enforcement
  point for "a user can only access their own tasks."
- **service/** holds business rules: validation, authorization/ownership
  checks, orchestrating repository calls. This is the layer the unit
  tests focus on most, using mocked repositories.
- **auth/** is kept small and isolated on purpose — JWT and password
  hashing are easy to get subtly wrong, so they live in one well-tested
  package rather than being duplicated across handlers.
- **config/** is the only place that reads environment variables. It
  fails fast at startup (e.g. refuses to boot with a missing/weak JWT
  secret) rather than failing mysteriously at request time.
- **database/** owns the GORM/PostgreSQL connection lifecycle and health
  checks; nothing else imports GORM or the postgres driver directly.
- **utils/** holds a typed `AppError` (so every layer speaks the same
  error language) and the HTTP response envelope helpers.
- **notifier/** owns the goroutine/channel/worker pipeline that logs a
  "Task Created" event without adding latency to the create-task request
  — see [Concurrency pipeline](#concurrency-pipeline-goroutines-channels-worker-context) below for the full walkthrough.

**pkg/logger** is deliberately outside `internal/` because a structured
logging wrapper like this is generic enough to be lifted into another
project unchanged.

**migrations/** are the source of truth for the production schema.
`AutoMigrate` also runs on startup, but only outside production — that's
convenient for local development, while real schema changes go through
reviewed, reversible SQL files.

**tests/integration** exercises the fully wired application (real router,
real handlers, real services, real repositories) against a real
PostgreSQL database — no mocks — proving the ownership isolation and the
full request lifecycle actually work end-to-end, not just against a
mocked interface.

## Concurrency pipeline: goroutines, channels, worker, context

Creating a task fires an asynchronous notification pipeline, built to
demonstrate (and correctly apply) five concepts that come up constantly in
Go interviews. The code is heavily commented at each step — this section
is the map; `internal/notifier/task_notifier.go` and
`internal/service/task_service.go` have the full explanations.

```
HTTP request                 CreateTask()          notifier goroutine        channel        background worker
─────────────                 ───────────           ──────────────────        ───────         ─────────────────
POST /tasks        ──▶  saves task to DB  ──▶  spawned by            ──▶  buffered   ──▶  Run() loop, started
returns 201                 returns          NotifyTaskCreated(),        (size 100     once at startup,
immediately, never          immediately      returns immediately;       by default)    logs "Task Created"
waits for the                                the actual channel send                   {task_id, title,
notification                                 happens on its own                        timestamp}
                                              goroutine
```

1. **Goroutine.** Every task creation launches a goroutine
   (`go func() { ... }()` inside `TaskNotifier.NotifyTaskCreated`) so the
   HTTP request is never slowed down by the notification pipeline. A
   timed smoke test in this project measured a task-creation request
   completing in ~13ms, with the "Task Created" log line appearing a few
   milliseconds later, independently.
2. **Channel.** That goroutine hands the event off through a buffered
   Go channel (`chan TaskCreatedEvent`) — the only connection between the
   many short-lived request goroutines (producers) and the one long-lived
   worker goroutine (consumer).
3. **Background worker.** `TaskNotifier.Run(ctx)` is started exactly
   once, in `cmd/api/main.go`, in its own goroutine, and loops forever
   (`for { select { ... } }`) until told to stop. Each event it receives
   is logged as `"Task Created"` with `task_id`, `title`, and `timestamp`
   as structured zap fields.
4. **Context, used correctly (and incorrectly, on purpose, to show why).**
   The request's `context.Context` is threaded through the synchronous
   path (`handler → service → repository → GORM`) so a client disconnect
   or timeout cancels the in-flight database query. The notifier
   goroutine deliberately does **not** reuse that request context — Gin
   cancels it the moment the handler returns, which can race the
   goroutine — and instead derives its own `context.WithTimeout(context.
   Background(), ...)` bounded by `NOTIFIER_ENQUEUE_TIMEOUT_SECONDS`. The
   worker itself runs under a separate, application-lifetime context
   created once in `main()` and cancelled once, during shutdown.
5. **Graceful shutdown.** On SIGINT/SIGTERM, `main()` runs an ordered
   sequence (see the numbered comments in `cmd/api/main.go`): stop
   accepting new HTTP connections and let in-flight handlers return →
   wait for any notifier goroutines still mid-flight to finish their
   enqueue attempt → cancel the worker's context → wait for the worker to
   drain the channel's buffer and actually exit → close the database pool.
   Every wait is bounded by `SERVER_SHUTDOWN_TIMEOUT_SECONDS`, so a stuck
   step can never hang the process forever.
6. **Error handling.** A full channel (worker unavailable/backed up)
   never blocks the producer forever and never fails the already-successful
   task-creation request — it times out and logs a structured warning
   instead. `internal/notifier/task_notifier_test.go` has a dedicated test
   for exactly this path.
7. **Structured logging.** Every log line here — the "Task Created" event,
   the drop-warning, the shutdown sequence — uses typed zap fields
   (`zap.String`, `zap.Time`, ...) rather than string interpolation, so a
   log aggregator can query on `task_id` directly.

Try it yourself: run `make run`, create a task, and watch the terminal —
the HTTP response and the `"Task Created"` log line arrive as two
separate, independently-timed events.

## Getting started

### Prerequisites

- Docker & Docker Compose (for the recommended path)
- Go 1.24+ (only needed for Option B, or for running tests locally)

### Option A — Docker Compose (recommended, zero manual steps)

```bash
docker compose up
```

That's it — no `cp .env.example .env`, no `createdb`, no migration command.
This repository ships with a working `.env` (see below) and the compose
stack runs three services in the right order automatically:

1. **postgres** — starts, and is only considered "up" once
   `pg_isready` succeeds (a Docker healthcheck).
2. **migrate** — a one-shot container (the official `migrate/migrate`
   image) that applies every file in [`migrations/`](./migrations) against
   that database and then exits; `api` won't start until this exits `0`
   (`depends_on: condition: service_completed_successfully`).
3. **api** — starts only after both of the above are satisfied.

Once it's up:

- API: `http://localhost:8080`
- Interactive API docs (Swagger UI): `http://localhost:8080/docs`
- Health: `http://localhost:8080/health/live` and `/health/ready`

Tear down with `docker compose down` (add `-v` to also drop the Postgres
volume). `make docker-up` / `make docker-down` are equivalent shortcuts.

A real `.env` is committed to this project specifically so the command
above works with nothing else required — see the warning at the top of
that file about rotating `JWT_SECRET` before deploying anywhere real.
`.env.example` remains as the sanitized template if you'd rather start
from scratch.

### Option B — Run locally against your own Postgres (no Docker)

```bash
cp .env.example .env
# edit .env: set DB_HOST/DB_PORT/DB_USER/DB_PASSWORD/DB_NAME to match
# your local Postgres, and set APP_ENV=development (or leave unset —
# that's the default outside Docker) plus a real JWT_SECRET

createdb task_management   # or: psql -c "CREATE DATABASE task_management;"

make run
# API available at http://localhost:8080
```

Outside `APP_ENV=production`, the app also runs GORM's `AutoMigrate` on
startup as a local-dev convenience — so Option B needs no separate
migration step either. The docker-compose stack (Option A) instead
defaults `APP_ENV` to `production`, which disables `AutoMigrate` and
relies solely on the dedicated `migrate` service above; that's the
behavior a real production deployment should have (reviewed, versioned
SQL migrations — see [`migrations/README.md`](./migrations/README.md) —
not a schema pushed automatically by the application binary).

### Environment variables

See [`.env.example`](./.env.example) for the full list with defaults and
explanations of each.

### API documentation

- **Swagger UI** (interactive, try-it-out): `GET /docs`
- **Raw OpenAPI 3.0 spec**: `GET /docs/openapi.yaml` — both are served
  directly by the running application from a spec embedded into the
  binary at compile time (see [`internal/docs`](./internal/docs)), so
  they work identically under `go run`, a standalone binary, or Docker,
  with no extra files or build step.
- **Plain-language reference**: [`docs/API.md`](./docs/API.md)

## API reference

Base path: `/api/v1`. Full request/response examples are in
[`docs/API.md`](./docs/API.md); try every endpoint interactively at
`GET /docs` (Swagger UI) once the app is running, or fetch the raw spec
from `GET /docs/openapi.yaml`.

| Method | Path            | Auth required | Description                     |
|--------|-----------------|:--------------:|----------------------------------|
| POST   | `/register`     | No             | Create an account, returns a JWT (stricter rate limit) |
| POST   | `/login`        | No             | Authenticate, returns a JWT (stricter rate limit) |
| POST   | `/tasks`        | Yes            | Create a task (`201` includes a `Location` header) |
| GET    | `/tasks`        | Yes            | List your tasks (`?status=`, `?search=`, `?sort_by=`, `?order=`, `?limit=`, `?offset=`) |
| GET    | `/tasks/:id`    | Yes            | Get one of your tasks by ID      |
| PATCH  | `/tasks/:id`    | Yes            | Partially update one of your tasks |
| DELETE | `/tasks/:id`    | Yes            | Delete one of your tasks         |
| GET    | `/health/live`  | No             | Liveness probe                   |
| GET    | `/health/ready` | No             | Readiness probe (checks the DB)  |

Authenticated requests send `Authorization: Bearer <access_token>`. Every
route is behind a per-IP rate limiter (default 10 req/s, burst 20;
`/register`/`/login` default to 1 req/s, burst 5) — see
[`docs/API.md`](docs/API.md) for the full error-code list, including the
`429`/`504`/`499` codes this project added in its senior-level review pass.

### Quick example

```bash
# Register (also logs you in)
curl -s -X POST http://localhost:8080/api/v1/register \
  -H "Content-Type: application/json" \
  -d '{"email":"jane@example.com","password":"supersecret123"}'

# Create a task (replace $TOKEN with the access_token from above)
curl -s -X POST http://localhost:8080/api/v1/tasks \
  -H "Content-Type: application/json" -H "Authorization: Bearer $TOKEN" \
  -d '{"title":"Learn Go","description":"Ship a portfolio project"}'

# List your tasks
curl -s http://localhost:8080/api/v1/tasks -H "Authorization: Bearer $TOKEN"

# Search, sort, and paginate
curl -s "http://localhost:8080/api/v1/tasks?search=learn&sort_by=title&order=asc&limit=10" \
  -H "Authorization: Bearer $TOKEN"

# Partially update a task (PATCH, not PUT — see docs/architecture.md).
# $TASK_ID is the "id" field from the create response above.
curl -s -X PATCH http://localhost:8080/api/v1/tasks/$TASK_ID \
  -H "Content-Type: application/json" -H "Authorization: Bearer $TOKEN" \
  -d '{"status":"completed"}'
```

## Changelog: iterative improvements

This project evolved over several iterations rather than being written
top-to-bottom in one pass. Along the way I added: rate limiting, request
validation, pagination, filtering, search, sorting, structured JSON
responses, a typed error wrapper, centralized configuration management,
repository interfaces for testability, custom middleware, REST convention
fixes (`PATCH` instead of `PUT`, a `Location` header on create),
production-grade logging, and a few security hardenings (security
headers, trusted-proxy configuration, SQL-injection-safe sorting).

Each one is explained in more detail — what changed, where in the code,
and why it mattered — in
[`docs/architecture.md`](docs/architecture.md#improvements-added-in-this-review-pass).
The rest of the deeper documentation is split across a few focused files
rather than one giant README section:

- [**Architecture**](docs/architecture.md) — system diagram, the
  middleware chain and why it's ordered the way it is, the full
  explanation of every improvement above, and the SQL-injection
  prevention mechanism in detail.
- [**Sequence diagrams**](docs/sequence-diagram.md) — task creation
  (including the async notification pipeline), login, and graceful
  shutdown, step by step.
- [**ER diagram**](docs/er-diagram.md) — the `users`/`tasks` schema and
  what each constraint/index is actually for.
- [**Performance optimizations**](docs/performance-optimizations.md) —
  what's optimized already, and what's deliberately deferred, with the
  reasoning either way.
- [**Future improvements**](docs/future-improvements.md) — a prioritized
  backlog, not a wish list.

## Testing

```bash
make test-unit          # fast, mocked-repository unit tests
make test-integration    # full HTTP + real Postgres tests (needs TEST_DB_* env vars, see Makefile)
make test                # everything
```

The integration suite includes a dedicated test,
`TestIntegration_UsersCannotAccessEachOthersTasks`, that proves — through
real HTTP requests with real JWTs against a real database — that one
user can never read, update, delete, or list another user's tasks.

`internal/notifier` has its own test suite (93%+ coverage) covering the
concurrency pipeline specifically: the worker logs a received event, a
full channel produces a warning instead of blocking forever, buffered
events are drained on shutdown rather than dropped, and
`NotifyTaskCreated` genuinely returns without waiting on the channel send.
All notifier and service tests pass under `-race`.

The senior-level review pass added its own tests, run in the same
`make test`/`-race` suite:

- `internal/repository/task_repository_sort_test.go` — the SQL-injection
  whitelist directly: a set of malicious `sort_by` values (`"; DROP TABLE
  tasks;--"`, `"1=1"`, etc.) all resolve to the safe default rather than
  ever reaching a SQL string.
- `internal/service/task_service_test.go` — rejects an unknown `sort_by`/
  `order` with a client-facing `400` before the request reaches the
  repository at all (defense in depth, tested at both layers).
- `internal/middleware/rate_limiter_middleware_test.go` — burst-then-429
  behavior, independent per-IP tracking, and the background cleanup loop
  actually evicting stale entries.
- `internal/middleware/timeout_middleware_test.go` — a slow handler
  observes `context.DeadlineExceeded` and is unblocked at the configured
  timeout, not the full duration of the slow operation.
- `internal/utils/errors_test.go` — `NewInternalError`'s classification of
  `context.DeadlineExceeded`/`context.Canceled` into the correct HTTP
  status and error code.

## Design notes / trade-offs

- **Errors** cross layer boundaries as a single typed `*utils.AppError`
  (code + message + HTTP status), so handlers translate any error into a
  response purely mechanically, with no per-endpoint error-code guessing.
- **UUIDs** are used for primary keys (generated in a GORM `BeforeCreate`
  hook) rather than auto-incrementing integers, so task/user IDs don't
  leak the size of the dataset and can't be enumerated.
- **Ownership enforcement is layered twice**: once in the service (which
  always passes the caller's userID down) and once in the repository
  (whose queries are literally incapable of fetching a task without a
  userID filter) — so a bug in one layer alone isn't enough to leak data.
- **AutoMigrate vs. versioned migrations**: AutoMigrate runs only outside
  `APP_ENV=production`, for local-dev convenience. Real deployments should
  apply the SQL files in `migrations/` via `golang-migrate` as a
  reviewed release step (see `migrations/README.md`).
- **Sort columns are whitelisted, not escaped.** `ORDER BY` takes a column
  identifier, which SQL parameter placeholders cannot bind — so unlike a
  `WHERE` value, there's no "safe" way to parameterize it. The fix is a
  fixed `map[string]string` checked at both the service layer (rejects an
  unknown column with `400`) and the repository layer (defaults instead,
  as a last line of defense) — see `docs/architecture.md#sql-injection-prevention`.
- **Rate limiting is per-process, not shared across replicas** — an
  explicit, documented trade-off (see `docs/performance-optimizations.md`
  and `docs/future-improvements.md`), not an oversight: fixing it means
  moving the token bucket's state into Redis, which is unnecessary
  complexity for a single-instance deployment.
- **The request timeout middleware never runs the handler on a second
  goroutine.** A common (and buggy) implementation races the handler
  against a timer on separate goroutines and has both potentially write
  to the same response. This project's `middleware.Timeout` instead
  attaches a deadline to the existing request context and lets the
  handler's own goroutine observe it naturally via `ctx.Done()` —
  see the doc comment on `internal/middleware/timeout_middleware.go`.
