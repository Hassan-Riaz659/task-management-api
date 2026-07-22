# Sequence Diagrams

## POST /tasks — create, respond, notify asynchronously

This is the sequence that demonstrates the goroutine/channel/background-worker
pattern (see `internal/notifier`). The key thing to notice: the response
goes back to the client *before* the notification is logged — the client
never waits on the background worker.

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant MW as Middleware chain<br/>(Recovery/Logger/Security/CORS/<br/>Timeout/RateLimit/Auth)
    participant H as TaskHandler
    participant S as TaskService
    participant R as TaskRepository
    participant DB as PostgreSQL
    participant N as TaskNotifier
    participant W as Background Worker<br/>(goroutine, started once in main.go)

    C->>MW: POST /api/v1/tasks {title, description}
    MW->>MW: rate limit check, JWT validation
    MW->>H: Create(c)
    H->>S: CreateTask(ctx, userID, req)
    S->>R: Create(ctx, task)
    R->>DB: INSERT INTO tasks (...)
    DB-->>R: OK (id, created_at)
    R-->>S: task
    S->>N: NotifyTaskCreated(taskID, title, createdAt)
    Note over S,N: NotifyTaskCreated spawns its own goroutine<br/>and returns immediately — does NOT block here
    N-->>S: (returns instantly)
    S-->>H: task
    H->>H: set Location header
    H-->>C: 201 Created {data: task}

    par asynchronously, after the response was already sent
        N->>N: goroutine: select { events<-event / ctx.Done() }
        N->>N: events channel (buffered)
        W->>N: receives event from channel
        W->>W: log "Task Created: id, title, timestamp"
    end
```

## POST /api/v1/login — authentication

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant H as AuthHandler
    participant S as AuthService
    participant R as UserRepository
    participant DB as PostgreSQL
    participant J as TokenManager (JWT)

    C->>H: POST /login {email, password}
    H->>S: Login(ctx, req)
    S->>R: FindByEmail(ctx, email)
    R->>DB: SELECT * FROM users WHERE email = ?
    DB-->>R: user row (or not found)
    alt user not found
        R-->>S: ErrNotFound
        S-->>H: 401 INVALID_CREDENTIALS
    else user found
        R-->>S: user
        S->>S: bcrypt.CompareHashAndPassword
        alt password mismatch
            S-->>H: 401 INVALID_CREDENTIALS
        else password OK
            S->>J: GenerateToken(userID, email)
            J-->>S: signed JWT
            S-->>H: AuthResponse{access_token, ...}
        end
    end
    H-->>C: 200/401
```

Note the same `401 INVALID_CREDENTIALS` is returned whether the email
doesn't exist or the password is wrong. This is deliberate: returning a
distinct error for "email not found" vs. "wrong password" would let an
attacker enumerate which emails are registered just by observing which
error comes back, so both cases are collapsed into the same generic
response.

## Graceful shutdown

```mermaid
sequenceDiagram
    autonumber
    participant OS as OS signal (SIGINT/SIGTERM)
    participant Main as main()
    participant Srv as http.Server
    participant Notif as TaskNotifier
    participant Worker as Background Worker goroutine
    participant DB as sql.DB pool

    OS->>Main: signal received on quit channel
    Main->>Srv: Shutdown(shutdownCtx)
    Srv-->>Main: stopped accepting new connections,<br/>in-flight handlers finished
    Main->>Notif: WaitInFlight(shutdownCtx)
    Note over Notif: waits for NotifyTaskCreated goroutines<br/>still trying to enqueue
    Notif-->>Main: done (or timed out)
    Main->>Worker: cancelWorkerCtx()
    Worker->>Worker: drain remaining buffered events, then return
    Main->>Notif: WaitWorkerDone(shutdownCtx)
    Notif-->>Main: worker confirmed stopped
    Main->>DB: sqlDB.Close()
    DB-->>Main: closed
    Main->>Main: process exits cleanly
```

Every step is bounded by the same `shutdownCtx` deadline
(`SERVER_SHUTDOWN_TIMEOUT_SECONDS`) — a stuck step logs a warning and the
shutdown proceeds to the next step regardless, so one hung component can
never prevent the process from exiting.
