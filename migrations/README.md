# Migrations

These versioned SQL files are the source of truth for the production
schema. The application also runs `AutoMigrate` on startup in non-production
environments purely for local development convenience (see
`internal/database/database.go`) — that path is intentionally skipped in
production so schema changes are always reviewed, ordered, and reversible.

## Automatic migrations in docker-compose

Running `docker compose up` applies every migration in this folder
automatically — no manual step required. The `migrate` service in
`docker-compose.yml` runs the official `migrate/migrate` image against
this folder (mounted read-only) once Postgres reports healthy, and the
`api` service waits for that container to exit successfully before it
starts. This is the same `migrate` CLI documented below, just run for you
as part of `docker compose up` instead of by hand.

## Applying migrations with golang-migrate manually

Install the CLI:

```bash
go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@latest
```

Apply all up migrations:

```bash
migrate -path ./migrations -database "$DATABASE_URL" up
```

Roll back the last migration:

```bash
migrate -path ./migrations -database "$DATABASE_URL" down 1
```

`$DATABASE_URL` should look like:

```
postgres://<user>:<password>@<host>:<port>/<dbname>?sslmode=disable
```

## Adding a new migration

```bash
migrate create -ext sql -dir migrations -seq add_some_column
```

This creates a matching `.up.sql` / `.down.sql` pair with the next
sequence number — always write both, so every change stays reversible.
