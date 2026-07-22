# Architecture

## System overview

```mermaid
flowchart TB
    Client["Client<br/>(browser / mobile / curl)"]

    subgraph API["Task Management API (Gin)"]
        direction TB
        MW["Global middleware chain<br/>Recovery → RequestLogger → SecurityHeaders → CORS → Timeout → RateLimiter"]
        AuthMW["RequireAuth (JWT)"]
        Handlers["Handlers<br/>AuthHandler / TaskHandler / HealthHandler"]
        Services["Services<br/>AuthService / TaskService"]
        Repos["Repositories<br/>UserRepository / TaskRepository"]
        Notifier["TaskNotifier<br/>(channel + background worker)"]
    end

    DB[("PostgreSQL")]
    Log["Structured logs (zap)<br/>stdout → log aggregator"]

    Client -->|HTTPS| MW
    MW --> AuthMW
    AuthMW --> Handlers
    MW -.->|public routes bypass| Handlers
    Handlers --> Services
    Services --> Repos
    Repos --> DB
    Services -->|fire-and-forget| Notifier
    Notifier --> Log
    Handlers --> Log
```

Every arrow above is a real dependency direction, and it only points one
way: handlers depend on services, services depend on repository
*interfaces* (not concrete GORM types), and nothing downstream ever
imports something upstream. That's what makes each layer independently
testable — `internal/service`'s tests use a hand-written repository mock
and never touch a database; `internal/handlers`' tests use a hand-written
service fake and never touch GORM or business logic.

## Request lifecycle (middleware chain)

```mermaid
flowchart LR
    A[Request] --> B[Recovery]
    B --> C[RequestLogger]
    C --> D[SecurityHeaders]
    D --> E[CORS]
    E --> F[Timeout]
    F --> G["RateLimiter (global)"]
    G --> H{"/register or /login?"}
    H -->|yes| I["RateLimiter (auth, stricter)"]
    H -->|no, /tasks/*| J["RequireAuth (JWT)"]
    I --> K[Handler]
    J --> K[Handler]
    K --> L[Service]
    L --> M[Repository]
```

Order matters and each choice is deliberate:

1. **Recovery** wraps everything else, so a panic anywhere downstream — a
   nil pointer in a handler, a bug in a future middleware — still returns
   a clean 500 instead of crashing the whole process and dropping every
   other in-flight request.
2. **RequestLogger** runs next so every request is recorded, including
   ones that fail auth or get rate-limited — you cannot investigate an
   attack you didn't log.
3. **SecurityHeaders** and **CORS** apply before routing so they land on
   every response, including preflight `OPTIONS` requests that never
   reach a handler.
4. **Timeout** wraps everything after it, bounding total request duration
   regardless of which handler runs.
5. **RateLimiter** (global, then the stricter auth-specific one) runs
   last among the global middleware, right before routing — there's no
   point spending a rate-limit token logging/CORS-checking a request
   that's about to be throttled anyway, but those cheaper protections
   still need to run first so throttled requests are still logged and
   still carry security headers.

## Improvements added in this review pass

Each item below states what changed, where, and — the part a junior
engineer's PR often skips — **why it matters**, i.e. what concretely
breaks without it.

### Rate limiter

**What**: `internal/middleware/rate_limiter_middleware.go` — a per-client-IP
token bucket (`golang.org/x/time/rate`), one profile for all `/api/v1`
routes and a stricter one for `/register`/`/login`.

**Why**: without it, a single client (malicious or just a buggy retry
loop) can exhaust database connections or CPU for every other user. Two
profiles instead of one matter because auth endpoints are the actual
target of credential-stuffing scripts — a limit loose enough to be
comfortable for normal `/tasks` traffic would be far too loose for
`/login`.

**Trade-off to know about**: this is in-process, per-instance state. Run
two replicas behind a load balancer and each gets its own independent
bucket per IP — a client could get roughly 2x the configured rate by
being routed to both. Fixing that requires a shared store (Redis) as the
bucket backend, deliberately out of scope here (see
`docs/future-improvements.md`).

### Request validation

**What**: unchanged in shape, audited in this pass — `go-playground/validator`
tags on every request DTO (`internal/models/dto.go`), enforced via Gin's
`ShouldBindJSON`, translated into a `VALIDATION_ERROR` by
`formatBindingError` (`internal/handlers/errors.go`).

**Why call it out**: validation belongs on the DTO the client sends, not
scattered as ad hoc `if` checks in handlers — one declarative source of
truth per field (`required`, `min`, `max`, `email`, etc.) instead of
validation logic duplicated (and inevitably drifting) across endpoints.

### Pagination

**What**: unchanged in shape — `limit`/`offset` on `GET /tasks`, clamped
server-side (default 20, max 100) in `internal/service/task_service.go`.

**Why the clamp matters**: without a hard max, `?limit=999999999` would
force the database (and the JSON encoder) to materialize an unbounded
result set for a single request — an easy, accidental denial-of-service
that costs the client nothing to trigger.

### Filtering

**What**: unchanged in shape — `?status=` on `GET /tasks`, validated
against the same `TaskStatus.IsValid()` used everywhere else in the
codebase, so "valid status" has exactly one definition.

### Search

**What**: new `?search=` parameter (`internal/repository/task_repository.go`),
case-insensitive substring match over `title`/`description` via
`ILIKE ... ESCAPE '\'`.

**Why the ESCAPE clause**: `LIKE`/`ILIKE` treat `%` and `_` as wildcards.
Without escaping a client's literal search term first (`escapeLike`), a
search for `"50% off"` would match far more than the literal text `50%
off` — a correctness bug, not a security one (the term is still a bound
parameter either way), but the kind of thing that looks fine in a demo
and returns garbage in production the first time a user searches for
something containing `%` or `_`.

### Sorting

**What**: new `?sort_by=`/`?order=` parameters, validated against a
whitelist **twice** — once in the service layer (`allowedSortFields`,
returns a client-facing `400` on an unknown field) and again in the
repository (`allowedSortColumns`, silently defaults to `created_at` as a
last line of defense).

**Why this is the one improvement that's actually a security fix, not
just a nicety**: see [SQL injection prevention](#sql-injection-prevention)
below — this is the one place in the whole API where a naive
implementation is directly exploitable.

### Structured JSON responses

**What**: unchanged in shape — every success response is `{"data": ...}`
(list endpoints add `meta`), every error is
`{"error": {"code", "message"}}` (`internal/utils/response.go`).

**Why**: a client (or a test) can write one response-parsing function for
the entire API instead of a bespoke shape per endpoint, and `code` gives
automated retry/error-handling logic something stable to branch on that
won't break when a message's wording is tweaked.

### Error wrapper

**What**: extended `internal/utils/errors.go` — `NewInternalError` now
classifies `context.DeadlineExceeded` → `504 TIMEOUT` and
`context.Canceled` → `499 CLIENT_CLOSED_REQUEST` instead of collapsing
every non-domain error into a generic `500`; added
`NewTooManyRequestsError` for the rate limiter.

**Why the classification matters operationally**: a `504`/`499` means the
client (or a deadline) gave up — that's expected behavior under load or a
flaky client connection, not a bug in this service. Lumping it into `500`
would pollute error-rate dashboards and could page an on-call engineer
for something that isn't actually broken.

### Configuration management

**What**: extended `internal/config/config.go` — new `RateLimitConfig`,
`ServerConfig.RequestTimeout`, `ServerConfig.TrustedProxies`.

**Why it's still centralized**: every new environment variable this pass
introduces goes through the same `Load()`/`validate()` path as everything
else — no new `os.Getenv` calls scattered into `main.go` or a handler.
That's what keeps "what can I configure, and what happens if I get it
wrong" answerable by reading one file.

### Repository interfaces / Dependency Injection

**What**: unchanged in shape, worth re-stating: every service depends on
an interface (`repository.TaskRepository`, `service.TaskNotifier`), and
`cmd/api/main.go` is the only place concrete implementations are
constructed and wired together.

**Why**: this is what let every new test in this pass (`task_service_test.go`'s
search/sort tests, the rate limiter tests) run against an in-memory fake
instead of a real Postgres instance, and what would let a future engineer
swap GORM for a different ORM without touching `internal/service` at all.

### Custom middleware

**What**: three new middlewares this pass —
`rate_limiter_middleware.go`, `security_headers_middleware.go`,
`timeout_middleware.go` — following the same shape as the existing
`auth_middleware.go`/`cors_middleware.go`/`recovery_middleware.go`:
a constructor that returns a `gin.HandlerFunc`, composed in `router.go`.

### HTTP status constants

**What**: unchanged in shape, worth re-stating: every status code in this
codebase is `net/http.StatusXxx` (or, for the one code the standard
library doesn't define — 499 — a documented local constant), never a bare
integer. `grep -rn "http.Status" internal/` finds every response code
this API can return in one pass.

### Proper REST conventions

**What**: `PUT /tasks/:id` → `PATCH /tasks/:id` (partial-update semantics
match the verb); `POST /tasks` now returns a `Location` header pointing at
the created resource.

**Why**: `PUT`'s HTTP-spec meaning is "replace this resource entirely
with the request body" — a client sending `{"status": "completed"}` via
`PUT` is, strictly, requesting that `title`/`description` be cleared too.
This API never implemented that (it always merged), so the verb was lying
about what the endpoint did. `PATCH` is the correct verb for partial
merge semantics.

### Production logging

**What**: unchanged in shape, worth re-stating: `pkg/logger` emits JSON in
production / human-readable console output in development, every log
line in a request's lifecycle carries the same `request_id`
(`internal/middleware/logger_middleware.go`), and 5xx errors are logged
server-side with the underlying wrapped error while the client only ever
sees the generic message (`internal/utils/response.go`).

### Security improvements

**What**: `SecurityHeaders` middleware (nosniff / frame-deny /
referrer-policy / permissions-policy / HSTS); `router.SetTrustedProxies`
wired from `SERVER_TRUSTED_PROXIES` (empty by default — trust no proxy);
the SQL-injection-safe sort whitelist described below; request-body
size limits already enforced by Gin's default `MaxMultipartMemory`/binding
behavior combined with the new per-request `Timeout`.

## SQL injection prevention

This is the one piece of new logic in this pass that is a genuine
vulnerability class, not just a best practice, so it gets its own
section.

```mermaid
flowchart LR
    Q["?sort_by=created_at; DROP TABLE tasks;--"] --> S["Service layer<br/>allowedSortFields map lookup"]
    S -->|not an exact key| R["400 VALIDATION_ERROR<br/>request rejected, never reaches SQL"]
    Q2["?sort_by=title"] --> S2["Service layer<br/>allowedSortFields map lookup"]
    S2 -->|exact key match| T["Repository layer<br/>allowedSortColumns map lookup<br/>(defense in depth)"]
    T --> O["ORDER BY title DESC<br/>(fixed, known-safe SQL text)"]
```

`WHERE` clause *values* (a search term, a status filter) are always safe
to parameterize — GORM/pgx send them to Postgres separately from the SQL
text, so there's no way for the driver to misinterpret them as SQL
syntax. An `ORDER BY` clause is different: it takes a column *identifier*,
and parameterized-query placeholders (`?`, `$1`) cannot bind an
identifier, only a value. `fmt.Sprintf("ORDER BY %s %s", sortBy, order)`
with client-controlled `sortBy` would be directly exploitable. The fix
used here — mapping the client's string through a fixed
`map[string]string` and rejecting (service layer) or defaulting
(repository layer) anything that isn't an exact key — means the SQL text
itself is always one of a small, fixed set of literals the code wrote,
never something built from request input.
