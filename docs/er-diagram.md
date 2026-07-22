# Entity-Relationship Diagram

```mermaid
erDiagram
    USERS ||--o{ TASKS : owns

    USERS {
        uuid id PK
        string email UK "unique, indexed"
        string password_hash "bcrypt, cost 12; never serialized (json:\"-\")"
        timestamp created_at
        timestamp updated_at
    }

    TASKS {
        uuid id PK
        uuid user_id FK "indexed; every query filters on this"
        string title
        string description
        string status "pending | in_progress | completed"
        timestamp created_at "default sort column"
        timestamp updated_at
    }
```

This matches the versioned schema in `migrations/000001_create_users_table.up.sql`
and `migrations/000002_create_tasks_table.up.sql` (the source of truth in
production; GORM's `AutoMigrate` only runs in non-production environments
for local-dev convenience — see `internal/database/database.go`).

A few things worth calling out to an interviewer:

- **`tasks.user_id` is a foreign key AND every repository query filters on
  it explicitly** (`internal/repository/task_repository.go`). The FK
  constraint prevents orphaned rows at the database level; the explicit
  `WHERE user_id = ?` on every single-task read/write is what actually
  enforces "a user can only access their own tasks" — the FK alone
  wouldn't stop user B from reading user A's task by ID.
- **`users.email` has a unique index**, enforced at the database level
  (not just application-level validation) — `internal/repository/postgres_errors.go`'s
  `isUniqueViolation` translates a Postgres `23505` error into the
  application's `CONFLICT` error code, so a race between two concurrent
  registration requests for the same email can't both succeed.
- **No soft-delete column.** `DELETE /tasks/:id` performs a real SQL
  `DELETE`. This is a deliberate simplicity choice for a portfolio-scale
  project — see `docs/future-improvements.md` for when a `deleted_at`
  column (and updating every query to filter `WHERE deleted_at IS NULL`)
  would become worth the added complexity.
