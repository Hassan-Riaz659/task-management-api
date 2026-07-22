package notifier

import (
	"context"
	"fmt"
	"sync"
)

// waitGroup wraps sync.WaitGroup to add a context-bounded wait.
//
// GO CONCEPT — sync.WaitGroup does not accept a context or a timeout: a
// plain wg.Wait() blocks forever if a tracked goroutine never calls Done().
// A very common real-world pattern (and interview question — "how do you
// wait for goroutines with a timeout?") is to run the blocking Wait() on
// its own goroutine and race it against ctx.Done() using select, which is
// exactly what WaitContext below does.
type waitGroup struct {
	sync.WaitGroup
}

// WaitContext blocks until either every Add'd goroutine has called Done,
// or ctx is cancelled/times out — whichever happens first.
//
// Note the trade-off: if ctx wins the race, the `go func` below is still
// blocked in w.Wait() and will leak until the tracked goroutines
// eventually call Done() on their own (they still will — we're not
// killing them, just no longer waiting for them). That's an intentional,
// bounded, self-resolving leak: acceptable during shutdown, where "give
// up waiting after N seconds" is more important than a few extra
// milliseconds of a goroutine that's about to exit anyway.
func (w *waitGroup) WaitContext(ctx context.Context) error {
	done := make(chan struct{})

	go func() {
		w.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("notifier: timed out waiting for in-flight notifications: %w", ctx.Err())
	}
}
