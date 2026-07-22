package notifier_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/hassanterhana/task-management-api/internal/notifier"
)

// newObservedNotifier builds a TaskNotifier backed by a zap "observer"
// core, which records every log entry in memory instead of writing it
// anywhere, so tests can assert on exactly what was logged without
// parsing stdout.
func newObservedNotifier(t *testing.T, bufferSize int, enqueueTimeout time.Duration) (*notifier.TaskNotifier, *observer.ObservedLogs) {
	t.Helper()
	core, logs := observer.New(zapcore.InfoLevel)
	n := notifier.NewTaskNotifier(zap.New(core), bufferSize, enqueueTimeout)
	return n, logs
}

// TestTaskNotifier_Run_LogsTaskCreated is the core assertion for the
// entire feature: a task handed to NotifyTaskCreated is eventually logged
// by the background worker with the exact fields the requirements ask
// for — task ID, title, and timestamp.
func TestTaskNotifier_Run_LogsTaskCreated(t *testing.T) {
	n, logs := newObservedNotifier(t, 10, time.Second)

	workerCtx, cancelWorker := context.WithCancel(context.Background())
	defer cancelWorker()

	// GO CONCEPT — starting the worker goroutine under test: exactly the
	// same call shape as cmd/api/main.go's `go taskNotifier.Run(workerCtx)`.
	go n.Run(workerCtx)

	taskID := uuid.New()
	createdAt := time.Now()
	n.NotifyTaskCreated(taskID, "Write integration tests", createdAt)

	// GO CONCEPT — testing asynchronous code without sleeping:
	// require.Eventually polls the condition on an interval instead of a
	// single fixed sleep, so the test is both fast on the happy path and
	// not flaky under load — a strictly better pattern than time.Sleep
	// followed by a single assertion.
	require.Eventually(t, func() bool {
		return logs.Len() >= 1
	}, time.Second, 5*time.Millisecond, "expected the worker to log the task-created event")

	entry := logs.All()[0]
	assert.Equal(t, "Task Created", entry.Message)

	fields := entry.ContextMap()
	assert.Equal(t, taskID.String(), fields["task_id"])
	assert.Equal(t, "Write integration tests", fields["title"])
	assert.Contains(t, fields, "timestamp")
}

// TestTaskNotifier_NotifyTaskCreated_DoesNotBlockCaller proves the
// "launch a goroutine, do not block the request" requirement directly:
// calling NotifyTaskCreated must return essentially immediately, even
// though the actual channel send happens on a separate goroutine.
func TestTaskNotifier_NotifyTaskCreated_DoesNotBlockCaller(t *testing.T) {
	// No worker running at all — if NotifyTaskCreated blocked the caller
	// waiting for a reader, this test would time out.
	n, _ := newObservedNotifier(t, 1, 100*time.Millisecond)

	start := time.Now()
	n.NotifyTaskCreated(uuid.New(), "Any title", time.Now())
	elapsed := time.Since(start)

	assert.Less(t, elapsed, 20*time.Millisecond,
		"NotifyTaskCreated must return immediately; the goroutine it launches does the waiting")
}

// TestTaskNotifier_NotifyTaskCreated_LogsWarningWhenChannelFull exercises
// the error-handling path: with no worker draining the channel and a
// buffer of size 1, the second event can't be enqueued within the short
// enqueueTimeout, so it must be logged as a warning rather than blocking
// forever or panicking.
func TestTaskNotifier_NotifyTaskCreated_LogsWarningWhenChannelFull(t *testing.T) {
	n, logs := newObservedNotifier(t, 1, 20*time.Millisecond)

	// Fill the only buffer slot. Nothing is reading from the channel (no
	// worker started in this test), so this first event just sits there.
	n.NotifyTaskCreated(uuid.New(), "First (fills the buffer)", time.Now())

	// This second event has nowhere to go and must time out.
	n.NotifyTaskCreated(uuid.New(), "Second (should be dropped)", time.Now())

	require.Eventually(t, func() bool {
		return logs.FilterMessageSnippet("dropping task-created notification").Len() >= 1
	}, time.Second, 5*time.Millisecond, "expected a warning log when the channel stays full past the enqueue timeout")

	entry := logs.FilterMessageSnippet("dropping task-created notification").All()[0]
	assert.Equal(t, zapcore.WarnLevel, entry.Level)
}

// TestTaskNotifier_Run_DrainsBufferedEventsOnShutdown proves the
// graceful-shutdown drain behavior: events that already made it into the
// channel before the worker's context was cancelled must still be
// processed, not silently discarded.
func TestTaskNotifier_Run_DrainsBufferedEventsOnShutdown(t *testing.T) {
	n, logs := newObservedNotifier(t, 10, time.Second)

	workerCtx, cancelWorker := context.WithCancel(context.Background())

	// Deliberately do NOT start the worker yet, so these three events
	// accumulate in the channel's buffer first. Each NotifyTaskCreated
	// call only spawns the goroutine that performs the send — it doesn't
	// wait for it — so without synchronization we'd have no guarantee the
	// sends actually landed in the buffer before we proceed.
	for i := 0; i < 3; i++ {
		n.NotifyTaskCreated(uuid.New(), "Buffered task", time.Now())
	}

	// GO CONCEPT — reusing the production WaitInFlight helper in a test:
	// this blocks until all 3 goroutines above have finished their
	// (buffered, therefore non-blocking) channel send, which is exactly
	// the synchronization cmd/api/main.go relies on during real shutdown
	// (step 8b) — proving it here doubles as a test of that same method.
	require.NoError(t, n.WaitInFlight(context.Background()))

	go n.Run(workerCtx)
	cancelWorker() // request shutdown right away — the drain must still run

	require.Eventually(t, func() bool {
		return logs.Len() == 3
	}, time.Second, 5*time.Millisecond, "expected all 3 buffered events to be drained and logged before Run() returns")

	require.NoError(t, n.WaitWorkerDone(context.Background()))
}
