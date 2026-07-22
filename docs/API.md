# API Reference

Base URL (local / docker-compose): `http://localhost:8080`
All request/response bodies are JSON. All endpoints are under `/api/v1`
except the two health checks and the docs endpoints below.

Prefer trying things interactively? Once the app is running, open
`http://localhost:8080/docs` for a live Swagger UI generated from the
same OpenAPI spec that's embedded in the binary
([`internal/docs/openapi.yaml`](../internal/docs/openapi.yaml)) — you can
execute real requests (including the bearer-token-protected task
endpoints) straight from the browser.

Every successful response is wrapped as `{"data": ...}` (list endpoints
additionally include a `meta` object with pagination info). Every error
response is wrapped as:

```json
{
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "email must be a valid email address"
  }
}
```

`code` is a stable, machine-readable identifier — branch on this, not on
the message text. Possible codes: `VALIDATION_ERROR`, `BAD_REQUEST`,
`UNAUTHORIZED`, `INVALID_CREDENTIALS`, `FORBIDDEN`, `NOT_FOUND`,
`CONFLICT`, `INTERNAL_ERROR`, `TOO_MANY_REQUESTS` (429, rate limited),
`TIMEOUT` (504, the request exceeded `SERVER_REQUEST_TIMEOUT_SECONDS`),
`CLIENT_CLOSED_REQUEST` (499, the client disconnected before the server
could respond).

Every response also carries a small set of security headers
(`X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`,
`Permissions-Policy`, `Strict-Transport-Security`) — see
[`docs/architecture.md`](architecture.md) for why each one is set.

**Rate limiting**: every `/api/v1` route is limited per client IP (default
10 req/s, burst 20); `/register` and `/login` are limited more strictly on
top of that (default 1 req/s, burst 5), since credential endpoints are the
most attractive target for automated abuse. Exceeding the limit returns
`429 Too Many Requests` with a `Retry-After` header. Configure via
`RATE_LIMIT_*` environment variables — see `.env.example`.

---

## Auth

### `POST /api/v1/register`

Create a new account. Returns an access token immediately (no separate
login step required after registering).

**Request body**

| Field    | Type   | Rules                          |
|----------|--------|---------------------------------|
| email    | string | required, valid email           |
| password | string | required, 8–72 characters       |

```json
{ "email": "jane@example.com", "password": "supersecret123" }
```

**Responses**

- `201 Created` —
  ```json
  {
    "data": {
      "access_token": "eyJhbGciOi...",
      "token_type": "Bearer",
      "expires_in": 3600,
      "user": { "id": "...", "email": "jane@example.com", "created_at": "..." }
    }
  }
  ```
- `400 Bad Request` — validation failed (`VALIDATION_ERROR`)
- `409 Conflict` — email already registered (`CONFLICT`)

### `POST /api/v1/login`

**Request body**

```json
{ "email": "jane@example.com", "password": "supersecret123" }
```

**Responses**

- `200 OK` — same shape as register's success response
- `400 Bad Request` — validation failed
- `401 Unauthorized` — wrong email/password (`INVALID_CREDENTIALS`) — the
  same code is used for "email not found" and "wrong password" so the API
  never leaks whether an email is registered

---

## Tasks

All task endpoints require `Authorization: Bearer <access_token>`.
Every endpoint below is implicitly scoped to the authenticated user —
task IDs belonging to another user always behave as if they don't exist
(`404`, never `403`).

### `POST /api/v1/tasks`

**Request body**

| Field       | Type   | Rules                                             |
|-------------|--------|------------------------------------------------------|
| title       | string | required, 1–255 characters                            |
| description | string | optional, up to 2000 characters                        |
| status      | string | optional, one of `pending` / `in_progress` / `completed` (defaults to `pending`) |

```json
{ "title": "Write report", "description": "Q3 numbers", "status": "pending" }
```

**Responses**

- `201 Created` — the created task. The response also carries a
  `Location: /api/v1/tasks/{id}` header pointing at the new resource, per
  REST convention.
- `400 Bad Request` — validation failed
- `401 Unauthorized` — missing/invalid token

### `GET /api/v1/tasks`

Query parameters (all optional):

| Param   | Type   | Notes                                                        |
|---------|--------|---------------------------------------------------------------|
| status  | string | filter by `pending` / `in_progress` / `completed`               |
| search  | string | case-insensitive substring match over title + description        |
| sort_by | string | one of `created_at` (default), `updated_at`, `title`, `status`    |
| order   | string | `asc` or `desc` (default `desc`)                                  |
| limit   | int    | page size, default 20, max 100                                    |
| offset  | int    | page offset, default 0                                             |

An unrecognized `sort_by`/`order` value returns `400 Bad Request` rather
than silently falling back to a default — the server only falls back
silently if malicious/unexpected input somehow reaches the repository
layer directly, as a last line of defense (see
[`docs/architecture.md`](architecture.md#sql-injection-prevention)).

**Response** — `200 OK`

```json
{
  "data": [ { "id": "...", "title": "...", "status": "pending", "...": "..." } ],
  "meta": { "total": 1, "limit": 20, "offset": 0 }
}
```

### `GET /api/v1/tasks/:id`

- `200 OK` — the task
- `400 Bad Request` — `:id` is not a valid UUID
- `404 Not Found` — no such task for this user

### `PATCH /api/v1/tasks/:id`

Partial update — send only the fields you want to change; at least one
of `title`, `description`, `status` is required. This is intentionally
`PATCH`, not `PUT`: `PUT` is defined as a full replacement of the
resource, which a partial body doesn't provide.

```json
{ "status": "completed" }
```

- `200 OK` — the updated task
- `400 Bad Request` — no fields provided, or validation failed
- `404 Not Found` — no such task for this user

### `DELETE /api/v1/tasks/:id`

- `204 No Content` — deleted
- `404 Not Found` — no such task for this user

---

## Health

### `GET /health/live`

Always returns `200 { "status": "ok" }` if the process is up. Used for
liveness probes.

### `GET /health/ready`

Returns `200 { "status": "ok" }` if the database is reachable, otherwise
`503 { "status": "unavailable", "reason": "database unreachable" }`. Used
for readiness probes.

---

## Docs

### `GET /docs`

Interactive Swagger UI, served from an HTML page embedded in the binary.

### `GET /docs/openapi.yaml`

The raw OpenAPI 3.0 spec that `/docs` renders, also embedded in the
binary — fetch this directly if you want to generate a client SDK or
import the spec into another tool (Postman, Insomnia, etc.).
