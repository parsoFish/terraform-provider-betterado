//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package testutils

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// Two locks with their own in-process mutex and one file stand for two test processes.
func poolLockTestPair(t *testing.T) (*poolLock, *poolLock) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pool.lock")
	a, b := newPoolLock(path), newPoolLock(path)
	a.poll, b.poll = time.Millisecond, time.Millisecond
	return a, b
}

func TestPoolLock_fileLockSerialisesProcesses(t *testing.T) {
	a, b := poolLockTestPair(t)
	release, err := a.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	other := poolLockAcquireAsync(context.Background(), b)
	poolLockExpectBlocked(t, other, "the other process")

	release()

	if err := poolLockExpectDone(t, other, "the other process"); err != nil {
		t.Fatalf("other process: %v", err)
	}
}

func TestPoolLock_fileLockWaitRespectsTheContextAndKeepsNothing(t *testing.T) {
	a, b := poolLockTestPair(t)
	release, err := a.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	waiter := poolLockAcquireAsync(ctx, b)
	poolLockExpectBlocked(t, waiter, "the other process")

	cancel()

	if err := poolLockExpectDone(t, waiter, "the cancelled waiter"); !errors.Is(err, context.Canceled) {
		t.Fatalf("waiter error = %v, want context.Canceled", err)
	}
	if len(b.sem) != 0 {
		t.Fatal("the cancelled waiter kept its in-process mutex")
	}
	release()
	// neither the file nor the mutex is left held
	if err := poolLockExpectDone(t, poolLockAcquireAsync(context.Background(), b), "a later holder"); err != nil {
		t.Fatalf("later holder: %v", err)
	}
}

func TestPoolLock_aFileThatCannotBeOpenedIsAnErrorAndReleasesTheMutex(t *testing.T) {
	l := newPoolLock(filepath.Join(t.TempDir(), "missing-directory", "pool.lock"))
	if _, err := l.Acquire(context.Background()); err == nil {
		t.Fatal("acquire succeeded although the lock file cannot be created")
	}
	if len(l.sem) != 0 {
		t.Fatal("a failed acquire left the in-process mutex held")
	}
}

func TestPoolLock_fileLockIsReleasedByRelease(t *testing.T) {
	a, b := poolLockTestPair(t)
	for i := 0; i < 3; i++ {
		first, err := a.Acquire(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		first()
		second, err := b.Acquire(context.Background())
		if err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
		second()
	}
}
