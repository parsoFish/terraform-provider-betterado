package testutils

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const poolLockTestWait = 10 * time.Second

// poolLockAcquireAsync starts an Acquire in a goroutine and returns its outcome channel.
func poolLockAcquireAsync(ctx context.Context, l *poolLock) <-chan error {
	done := make(chan error, 1)
	go func() {
		release, err := l.Acquire(ctx)
		if err == nil {
			release()
		}
		done <- err
	}()
	return done
}

func poolLockExpectBlocked(t *testing.T, done <-chan error, what string) {
	t.Helper()
	select {
	case err := <-done:
		t.Fatalf("%s did not wait for the lock (err=%v)", what, err)
	case <-time.After(60 * time.Millisecond):
	}
}

func poolLockExpectDone(t *testing.T, done <-chan error, what string) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(poolLockTestWait):
		t.Fatalf("%s never got the lock", what)
		return nil
	}
}

func TestPoolLock_inProcessHoldersTakeTurns(t *testing.T) {
	l := newPoolLock("")
	release, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second := poolLockAcquireAsync(context.Background(), l)
	poolLockExpectBlocked(t, second, "the second holder")

	release()

	if err := poolLockExpectDone(t, second, "the second holder"); err != nil {
		t.Fatalf("second holder: %v", err)
	}
}

func TestPoolLock_waitingRespectsTheContext(t *testing.T) {
	l := newPoolLock("")
	release, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	waiter := poolLockAcquireAsync(ctx, l)
	poolLockExpectBlocked(t, waiter, "the waiter")

	cancel()

	if err := poolLockExpectDone(t, waiter, "the cancelled waiter"); !errors.Is(err, context.Canceled) {
		t.Fatalf("waiter error = %v, want context.Canceled", err)
	}
	release()
	// the cancelled waiter must not have kept or consumed the lock
	if err := poolLockExpectDone(t, poolLockAcquireAsync(context.Background(), l), "a later holder"); err != nil {
		t.Fatalf("later holder: %v", err)
	}
}

func TestPoolLock_aDoneContextNeverTakesAFreeLock(t *testing.T) {
	l := newPoolLock("")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for i := 0; i < 50; i++ {
		if _, err := l.Acquire(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("acquire %d with a done context: err = %v, want context.Canceled", i, err)
		}
	}
	if len(l.sem) != 0 {
		t.Fatal("a failed acquire left the lock held")
	}
}

func TestPoolLock_releaseIsIdempotentAndNeverReleasesAnotherHolder(t *testing.T) {
	l := newPoolLock("")
	first, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	first()
	second, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	first() // a second call by the first holder
	poolLockExpectBlocked(t, poolLockAcquireAsync(context.Background(), l), "a third holder while the second still holds")
	second()
}

func TestPoolLock_aNilLockTakesNothing(t *testing.T) {
	var l *poolLock
	release, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	release()
}

func TestPoolLockFromEnv_unsetIsInProcessOnly(t *testing.T) {
	t.Setenv(PoolLockEnvVar, "")
	l := poolLockFromEnv()
	if l.path != "" {
		t.Fatalf("path = %q, want none when %s is unset", l.path, PoolLockEnvVar)
	}
	release, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// every poolLockFromEnv shares the process mutex
	poolLockExpectBlocked(t, poolLockAcquireAsync(context.Background(), poolLockFromEnv()), "another env lock")
	release()
}

func TestPoolLockFromEnv_readsThePath(t *testing.T) {
	want := filepath.Join(t.TempDir(), "pool.lock")
	t.Setenv(PoolLockEnvVar, want)
	if got := poolLockFromEnv().path; got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}
}

func TestPoolLock_unsetCreatesNoFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	release, err := newPoolLock("").Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	release()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("directory = %v (err %v), want no file written", entries, err)
	}
}
