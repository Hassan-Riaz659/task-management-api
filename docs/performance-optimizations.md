# Performance Optimizations

Optimizations already in the codebase, followed by ones deliberately left
out (with the reasoning for why, and what would justify adding them).

## Already in place

**Database indexes matched to actual query patterns.** Every task query
filters on `user_id` (`idx_tasks_user_id`), and the status filter combined
with the ownership filter is covered by a composite index
(`idx_tasks_user_id_status`) — see `migrations/000002_create_tasks_table.up.sql`.
An index that doesn't match how the application actually queries is
close to useless; these two were chosen by reading
`internal/repository/task_repository.go`'s actual `WHERE` clauses, not
added speculatively.

**Connection pooling, tuned via config, not hardcoded.**
`DB_MAX_OPEN_CONNS`/`DB_MAX_IDLE_CONNS`/`DB_CONN_MAX_LIFETIME_SECONDS`
(`internal/config/config.go`) are environment-driven so the pool can be
sized to the actual deployment (available Postgres `max_connections`,
number of API replicas) without a code change.

**Pagination is mandatory, not optional.** `ListTasks` clamps `limit` to
a max of 100 unconditionally (`internal/service/task_service.go`) — a
client cannot force the service to load and JSON-encode an unbounded
result set, which would otherwise degrade both database and API latency
under an innocuous-looking `?limit=999999`.

**The notification pipeline never adds latency to the request path.**
`CreateTask` returns to the client immediately after the database insert;
the "task created" log line is produced by a background worker consuming
a buffered channel, entirely off the request's critical path (see
`docs/sequence-diagram.md`). This is the single biggest latency win in
the codebase, and it's a design decision, not a tuning parameter.

**Per-request timeout prevents one slow request from holding a
connection indefinitely.** `middleware.Timeout` bounds how long any
request can run; combined with `ctx`-aware repository calls, a stuck
query is cancelled rather than holding a pool connection (and a goroutine)
open forever.

## Deliberately not done (yet), and why

**No caching layer (Redis or in-memory) in front of `GET /tasks`.**
Task data is per-user, frequently mutated (status changes constantly),
and the dataset per user is small — caching would add invalidation
complexity for a workload that doesn't obviously benefit from it yet. It
becomes worth doing once read traffic significantly exceeds write traffic
for the same users, or once a `GET /tasks` query becomes measurably slow
under real data volume (which the current indexes should postpone for a
long time).

**No full-text search index (`pg_trgm`/`tsvector`) for `?search=`.**
The current implementation is a plain `ILIKE '%term%'` scan
(`internal/repository/task_repository.go`), which cannot use a standard
B-tree index and degrades to a sequential scan as the `tasks` table
grows. This is an intentional simplicity trade-off for a portfolio-scale
project. The concrete fix, when it's warranted: add a trigram index
(`CREATE EXTENSION pg_trgm; CREATE INDEX ... USING gin (title
gin_trgm_ops)`) or move to Postgres full-text search
(`tsvector`/`tsquery`) if the search needs to also support relevance
ranking, not just substring matching.

**No read replica / query splitting.** All reads and writes go to the
same Postgres instance. Justified for now — this is a single-instance
portfolio deployment, not a multi-region production service — but would
be the first thing to add if read load became the bottleneck, since this
codebase's clean repository-interface boundary makes it straightforward
to route read-only repository methods to a replica connection without
touching the service layer at all.

**Rate limiting is per-instance, not shared across replicas.** Documented
in `docs/architecture.md`'s rate limiter section: running multiple API
instances behind a load balancer means each instance's `IPRateLimiter`
tracks its own bucket per IP, so a client's effective limit scales with
replica count. Fine for a single instance; the fix for a multi-replica
deployment is a shared backing store (Redis, using `INCR`+`EXPIRE` or a
Lua-scripted token bucket) instead of the in-process `map[string]*visitor`.

**No response compression (gzip).** Task list responses are small JSON
payloads; compression overhead would likely cost more CPU than it saves
in bandwidth at this response size. Worth revisiting if `TaskResponse`
payloads grow significantly (e.g. if a future version embeds related
data).

**No prepared-statement caching tuning beyond GORM's defaults.** GORM/pgx
already cache prepared statements per connection by default; no evidence
in this codebase's query patterns (all straightforward single-table
CRUD) suggests custom tuning here would matter before other, larger
wins (indexes, caching) are exhausted first.
