package testutils

// A mutex that waits for a context. Only the concurrent probe uses it, to hold trials
// one at a time under conditions b and c. The measurement it served found that
// serialising restores does not make a project report its default team any more often
// and costs minutes, so the pool does not take a lock (see poolDefaultTeamWait).

import (
	"context"
	"fmt"
	"sync"
)

// poolLock serialises its holders. A nil *poolLock takes no lock.
type poolLock struct {
	sem chan struct{}
}

func newPoolLock() *poolLock {
	return &poolLock{sem: make(chan struct{}, 1)}
}

// Acquire waits for the lock, or for ctx to end, and returns the function that
// releases it. The function is safe to call more than once; only the first call
// releases. On any error nothing is held.
func (l *poolLock) Acquire(ctx context.Context) (func(), error) {
	if l == nil || l.sem == nil {
		return func() {}, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("waiting for the probe lock: %w", err)
	}
	select {
	case l.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting for the probe lock: %w", ctx.Err())
	}
	var once sync.Once
	return func() { once.Do(func() { <-l.sem }) }, nil
}
