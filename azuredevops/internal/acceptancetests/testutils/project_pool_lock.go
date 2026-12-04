package testutils

// The pool's acquire lock: an in-process mutex that waits for a context, optionally
// joined by an advisory file lock shared by every test process on the machine.

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"
)

// PoolLockEnvVar names the file the pool's acquire lock is taken on, so that every
// test process that uses the same organisation shares one lock. Unset, the lock is an
// in-process mutex only.
const PoolLockEnvVar = "AZDO_TEST_PROJECT_POOL_LOCK"

// poolLockPollInterval is how often a waiter retries a file lock that is held.
const poolLockPollInterval = 250 * time.Millisecond

// poolProcessSem is the in-process part of the lock every poolLockFromEnv shares.
var poolProcessSem = make(chan struct{}, 1)

// poolLock serialises its holders: one at a time in the process, and, when path is set,
// one at a time across every process that locks the same file. The zero value and a nil
// *poolLock take no lock.
type poolLock struct {
	sem  chan struct{}
	path string
	poll time.Duration
}

// newPoolLock returns a lock with its own in-process mutex (for the probe and the tests).
func newPoolLock(path string) *poolLock {
	return &poolLock{sem: make(chan struct{}, 1), path: path, poll: poolLockPollInterval}
}

// poolLockFromEnv returns the process-wide lock, on the file PoolLockEnvVar names.
func poolLockFromEnv() *poolLock {
	return &poolLock{sem: poolProcessSem, path: os.Getenv(PoolLockEnvVar), poll: poolLockPollInterval}
}

// Acquire waits for the lock, or for ctx to end, and returns the function that
// releases it. The function is safe to call more than once; only the first call
// releases. On any error nothing is held.
func (l *poolLock) Acquire(ctx context.Context) (func(), error) {
	if l == nil || l.sem == nil {
		return func() {}, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("project pool: waiting for the pool lock: %w", err)
	}
	select {
	case l.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("project pool: waiting for the pool lock: %w", ctx.Err())
	}
	if l.path == "" {
		return poolOnce(func() { <-l.sem }), nil
	}
	unlockFile, err := poolFileLock(ctx, l.path, l.poll)
	if err != nil {
		<-l.sem
		return nil, fmt.Errorf("project pool: waiting for the pool lock file: %w", err)
	}
	return poolOnce(func() {
		unlockFile()
		<-l.sem
	}), nil
}

// poolOnce makes f run at most once however often the result is called.
func poolOnce(f func()) func() {
	var once sync.Once
	return func() { once.Do(f) }
}
