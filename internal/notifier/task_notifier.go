// Package notifier implements a small in-process producer/consumer
// pipeline for "task created" events. It exists to demonstrate — and
// actually use correctly — four Go concepts that come up constantly in
// backend interviews: goroutines, channels, the long-lived background
// worker pattern, and context-aware graceful shutdown.
//
// The shape of the pipeline is:
//
//	HTTP request goroutine            background worker goroutine
//	──────────────────────            ───────────────────────────
//	CreateTask() saves the task  ──▶  events channel  ──▶  Run() loop
//	  fires NotifyTaskCreated()        (buffered)            logs "Task Created"
//	  which spawns a goroutine
//	  and returns immediately
//	  (request is NOT blocked)
//
// Exactly one goroutine ever reads from the channel (the worker started
// once in cmd/api/main.go), and many short-lived goroutines — one per
// task creation — write to it. That single-reader/many-writer shape is
// what makes an unbuffered-or-buffered Go channel a good fit here: it's
// safe for concurrent use without any extra locking on our part.
package notifier

import (
	"context"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

// TaskCreatedEvent is the payload handed from the HTTP-request goroutine
// to the background worker. It is intentionally a small, independent
// struct — not *models.Task — so the worker (and the channel itself)
// never has a reference back into GORM's model or the database session
// that created it. That decoupling matters because the event may still
// be sitting in the channel's buffer, or actively being processed, after
// the original database transaction/request has already completed.
type TaskCreatedEvent struct {
	TaskID    uuid.UUID
	Title     string
	CreatedAt time.Time
}

// TaskNotifier owns the channel and the background worker that drains it.
//
// GO CONCEPT — Channel:
// `events` is the channel connecting producers (request goroutines calling
// NotifyTaskCreated) to the single consumer (the Run loop below). It is
// buffered so a burst of task creations doesn't force each request
// goroutine to wait for the previous event to be logged before it can
// hand off its own — the buffer absorbs short bursts; enqueueTimeout
// bounds how long a producer will wait if the buffer is ever full.
type TaskNotifier struct {
	events         chan TaskCreatedEvent
	logger         *zap.Logger
	enqueueTimeout time.Duration

	// inFlight tracks goroutines that have been spawned by
	// NotifyTaskCreated but have not yet finished trying to enqueue their
	// event. Graceful shutdown waits on this before it tells the worker
	// to stop, so a request that completed a split second before
	// shutdown began doesn't lose its notification.
	//
	// GO CONCEPT — sync.WaitGroup for goroutine lifecycle tracking:
	// a WaitGroup is the standard way to answer "have all the goroutines
	// I fired off actually finished yet?" — Add before starting work,
	// Done when it finishes, Wait blocks until the count returns to zero.
	inFlight waitGroup

	// workerDone is closed by Run() when it returns, so Shutdown can
	// block until the worker goroutine has actually exited (not just
	// been *asked* to exit) before the process terminates.
	workerDone chan struct{}
}

// NewTaskNotifier builds a TaskNotifier with the given log sink, channel
// buffer size, and per-event enqueue timeout (how long a producer
// goroutine will wait for room in the channel before giving up and
// logging a warning instead of blocking forever).
func NewTaskNotifier(logger *zap.Logger, bufferSize int, enqueueTimeout time.Duration) *TaskNotifier {
	return &TaskNotifier{
		events:         make(chan TaskCreatedEvent, bufferSize),
		logger:         logger,
		enqueueTimeout: enqueueTimeout,
		workerDone:     make(chan struct{}),
	}
}

// NotifyTaskCreated is called synchronously from the task-creation code
// path (internal/service.taskService.CreateTask) immediately after a task
// is persisted.
//
// GO CONCEPT — Goroutine (fire-and-forget, non-blocking caller):
// The `go func() { ... }()` below is the actual "launch a goroutine, do
// not block the request" requirement. NotifyTaskCreated itself returns to
// its caller instantly — the enqueue attempt (and the timeout/backpressure
// handling around it) happens concurrently, on its own goroutine, after
// the caller (and therefore the HTTP handler, and therefore the client's
// response) has already moved on.
//
// GO CONCEPT — why NOT the request's context.Context:
// It might look natural to pass c.Request.Context() in here so the
// enqueue "cancels along with the request". That would be a bug: Gin
// cancels the request context the moment the handler returns and the
// response has been written, which happens concurrently with — maybe even
// before — this goroutine gets scheduled. Using the request context here
// would make the notification randomly fail depending on goroutine
// scheduling, defeating the entire point of doing this asynchronously.
// Instead we derive a fresh, independent context.WithTimeout from
// context.Background(): its lifetime is tied to the notification attempt
// itself, not to the HTTP request that triggered it.
func (n *TaskNotifier) NotifyTaskCreated(taskID uuid.UUID, title string, createdAt time.Time) {
	n.inFlight.Add(1)

	go func() {
		defer n.inFlight.Done()

		event := TaskCreatedEvent{TaskID: taskID, Title: title, CreatedAt: createdAt}

		ctx, cancel := context.WithTimeout(context.Background(), n.enqueueTimeout)
		defer cancel()

		// GO CONCEPT — select for a non-blocking-with-timeout channel send:
		// `case n.events <- event` succeeds as soon as there is buffer
		// space (or the worker is ready to receive). `case <-ctx.Done()`
		// fires if that hasn't happened within enqueueTimeout. Without
		// this second case, a full channel (e.g. because the worker
		// crashed or is stuck) would leak this goroutine forever, blocked
		// on the send — a classic Go goroutine leak.
		select {
		case n.events <- event:
			// Handed off successfully; the worker goroutine owns it now.
		case <-ctx.Done():
			// GO CONCEPT — proper error handling for a non-critical,
			// best-effort side effect: a dropped notification must never
			// fail the user-facing task-creation request (it already
			// succeeded and was already returned to the client by the
			// time this runs), so we only log it — structured, at Warn
			// level, with enough fields to investigate — rather than
			// propagating an error anywhere.
			n.logger.Warn("dropping task-created notification: channel full/worker unavailable",
				zap.String("task_id", taskID.String()),
				zap.String("title", title),
				zap.Duration("waited", n.enqueueTimeout),
			)
		}
	}()
}

// Run is the background worker: it continuously listens on the events
// channel and logs each task-created event as it arrives. It is started
// exactly once, in cmd/api/main.go, in its own goroutine, and runs for
// the lifetime of the process.
//
// GO CONCEPT — the background worker pattern:
// A worker is just "a goroutine with a for-loop that never returns until
// told to." The `for { select { ... } }` shape below is the idiomatic Go
// way to write one: block until *either* new work arrives on a channel
// *or* a cancellation signal arrives on ctx.Done(), and react to whichever
// happens first.
//
// GO CONCEPT — context for graceful shutdown of a long-lived goroutine:
// ctx here is NOT a request context — it's an application-lifetime
// context created once in main.go and cancelled exactly once, when the
// process is shutting down. Cancelling it is how main.go tells this
// worker "finish what's already in the channel, then stop", without any
// shared mutable "shouldStop bool" or similar ad hoc signaling.
func (n *TaskNotifier) Run(ctx context.Context) {
	defer close(n.workerDone)

	for {
		select {
		case event := <-n.events:
			n.logTaskCreated(event)

		case <-ctx.Done():
			// Shutdown was requested. Drain whatever is already sitting
			// in the buffered channel before exiting, so events that were
			// successfully handed off by a request goroutine are still
			// processed rather than silently discarded.
			n.drainRemaining()
			return
		}
	}
}

// logTaskCreated writes the single structured log line this whole
// pipeline exists to produce.
//
// GO CONCEPT — structured logging:
// Each piece of data (task_id, title, timestamp) is its own typed field
// rather than being interpolated into a message string. That makes the
// log line machine-parseable — a log aggregator can filter/alert on
// `task_id` directly — instead of requiring a regex over free text.
func (n *TaskNotifier) logTaskCreated(event TaskCreatedEvent) {
	n.logger.Info("Task Created",
		zap.String("task_id", event.TaskID.String()),
		zap.String("title", event.Title),
		zap.Time("timestamp", event.CreatedAt),
	)
}

// drainRemaining flushes any events still sitting in the channel's buffer
// at shutdown time. It uses `select` with a `default` case — the
// non-blocking-receive idiom — to loop "as long as there's something
// ready right now" and stop the instant the channel is empty, instead of
// blocking and waiting for more events that will never come once
// producers have stopped sending.
func (n *TaskNotifier) drainRemaining() {
	for {
		select {
		case event := <-n.events:
			n.logTaskCreated(event)
		default:
			return
		}
	}
}

// WaitInFlight blocks until every goroutine spawned by NotifyTaskCreated
// has finished attempting its enqueue (either it succeeded, or it hit its
// own enqueueTimeout and logged a warning) — or ctx is done first.
//
// This is step 2 of the application's graceful shutdown sequence (see
// cmd/api/main.go): after http.Server.Shutdown returns, all in-flight
// HTTP *handlers* have finished, but a handler that returned a moment
// earlier may have left behind a still-running NotifyTaskCreated
// goroutine (that's the whole point of "don't block the request"). We
// wait for those here, BEFORE telling the background worker to stop, so
// their events still land in a channel that's actively being drained.
func (n *TaskNotifier) WaitInFlight(ctx context.Context) error {
	return n.inFlight.WaitContext(ctx)
}

// WaitWorkerDone blocks until the background worker's Run loop has
// observed its context being cancelled, drained any remaining buffered
// events, and returned — or ctx is done first.
//
// This is step 4 of the shutdown sequence, called after main.go has
// cancelled the worker's context (step 3). Waiting here is what
// guarantees the process doesn't exit mid-drain, silently dropping
// events that were already safely inside the channel.
func (n *TaskNotifier) WaitWorkerDone(ctx context.Context) error {
	select {
	case <-n.workerDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
