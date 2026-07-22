# Future Improvements

Concrete next steps, ordered roughly by how soon they'd matter for a real
deployment — not a wish list, a prioritized backlog.

## Near-term (would do before any real production traffic)

1. **Distributed rate limiting.** Replace the in-process
   `map[string]*visitor` (`internal/middleware/rate_limiter_middleware.go`)
   with a Redis-backed token bucket once running more than one API
   replica — otherwise the effective per-client limit scales with replica
   count, silently weakening the protection this feature exists to
   provide.
2. **Refresh tokens.** Currently only a short-lived access token exists
   (`JWT_ACCESS_TOKEN_TTL_SECONDS`, default 1 hour) — a client has no way
   to obtain a new one without the user logging in again. A refresh-token
   flow (a longer-lived, single-use, revocable token exchanged for a new
   access token) is the standard fix, and would need a `refresh_tokens`
   table (so tokens can be revoked/rotated) rather than another stateless
   JWT.
3. **Structured audit logging for security-relevant events.** Registration,
   login failures, and rate-limit rejections are logged, but not yet as a
   distinct, queryable "security event" stream separate from general
   request logs — worth splitting out once there's a real need to alert
   on e.g. a spike in failed logins from one IP.
4. **CI pipeline.** Nothing in this repository currently runs `go build`,
   `go vet`, `go test -race`, and `gofmt -l` automatically on every push —
   see the `Makefile` targets that already exist for each of these; wiring
   them into GitHub Actions (or equivalent) is mechanical and should be
   one of the first things added.

## Medium-term (once the API has real, growing usage)

5. **Soft deletes for tasks.** `DELETE /tasks/:id` performs a real SQL
   delete. A `deleted_at TIMESTAMPTZ` column plus a `WHERE deleted_at IS
   NULL` filter on every read query would allow "undo," audit history, and
   analytics on deleted items — deliberately left out for now since it
   adds a filter that has to be remembered on every future query touching
   `tasks`, which is real ongoing complexity, not a one-time cost.
6. **Full-text search** (`pg_trgm` or `tsvector`) once `?search=`'s
   current `ILIKE` scan becomes a measurable bottleneck — see
   `docs/performance-optimizations.md` for the specific migration.
7. **Read replica support**, routed through the existing repository
   interfaces without touching the service layer — see
   `docs/performance-optimizations.md`.
8. **Idempotency keys for `POST /tasks`.** A client retrying a timed-out
   create request (increasingly likely now that `middleware.Timeout`
   exists) currently has no way to avoid creating a duplicate task. An
   `Idempotency-Key` header, checked against a short-lived store before
   processing, is the standard REST API fix.
9. **API versioning strategy beyond the `/api/v1` prefix.** The prefix
   exists, but there's no documented policy yet for what a breaking `v2`
   change would look like, how long `v1` would be supported alongside it,
   or how that'd be communicated to API consumers.

## Longer-term (larger architectural changes)

10. **Split the notification worker into a real message queue** (e.g.
    Kafka, RabbitMQ, or a Postgres-backed outbox table) if "task created"
    events ever need to be consumed by more than one internal worker, or
    survive a full process restart — the current in-memory channel
    (`internal/notifier`) is appropriately simple for a single log line,
    but events are lost if the process crashes between accepting them
    into the channel and the worker logging them.
11. **Multi-tenancy beyond per-user ownership**, if this ever needs to
    support teams/organizations sharing tasks rather than strictly
    per-user isolation — a meaningfully different data model (a
    `tasks.owner_id` plus a separate sharing/permissions table), not a
    small addition to the current schema.
12. **OpenTelemetry tracing** across the handler → service → repository →
    database call chain, so a slow request can be diagnosed by which
    layer actually spent the time, rather than only having the
    request-level latency this project currently logs.
13. **Formal API contract testing** (e.g. validating the OpenAPI spec
    against real request/response pairs in CI) so `internal/docs/openapi.yaml`
    can never silently drift from what the API actually does.
