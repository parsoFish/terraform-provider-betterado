package testutils

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPoolFileLock_holdersTakeTurnsAcrossOpenFiles(t *testing.T) {
	dir := t.TempDir()
	first, err := newPoolFileLock(dir, "https://example.invalid/fabrikam")
	if err != nil {
		t.Fatal(err)
	}
	// a second lock on the same file stands for another process: its own open file
	second, err := newPoolFileLock(dir, "https://example.invalid/fabrikam/")
	if err != nil {
		t.Fatal(err)
	}
	if first.path != second.path {
		t.Fatalf("the same organisation must share one lock file: %q vs %q", first.path, second.path)
	}
	unlock, err := first.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	blocked, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	if _, err := second.Acquire(blocked); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a second holder = %v, want to wait until its context ends", err)
	}
	unlock()
	unlock() // idempotent
	again, err := second.Acquire(context.Background())
	if err != nil {
		t.Fatalf("the lock must be free after the release: %v", err)
	}
	again()
}

func TestPoolFileLock_oneFilePerOrganisationAndNoOrganisationNameInIt(t *testing.T) {
	dir := t.TempDir()
	a, errA := newPoolFileLock(dir, "https://dev.azure.com/fabrikam")
	b, errB := newPoolFileLock(dir, "https://dev.azure.com/contoso")
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	if a.path == b.path {
		t.Fatal("two organisations must not share a lock")
	}
	for _, l := range []*poolFileLock{a, b} {
		base := filepath.Base(l.path)
		if strings.Contains(base, "fabrikam") || strings.Contains(base, "contoso") || strings.Contains(base, "azure") {
			t.Errorf("lock file name %q carries the organisation", base)
		}
	}
	unlockA, err := a.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer unlockA()
	unlockB, err := b.Acquire(context.Background())
	if err != nil {
		t.Fatalf("another organisation's lock must be free: %v", err)
	}
	unlockB()
}

func TestPoolFileLock_refusesWhatItCannotLock(t *testing.T) {
	if _, err := newPoolFileLock("", "https://example.invalid/fabrikam"); err == nil {
		t.Error("an empty directory must be refused")
	}
	if _, err := newPoolFileLock(t.TempDir(), "  "); err == nil {
		t.Error("an empty organisation must be refused")
	}
	var nilLock *poolFileLock
	if _, err := nilLock.Acquire(context.Background()); err == nil {
		t.Error("a nil lock must be an error, not a silent no-lock")
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	lock, err := newPoolFileLock(t.TempDir(), "https://example.invalid/fabrikam")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lock.Acquire(ended); !errors.Is(err, context.Canceled) {
		t.Errorf("a done context must not take the lock, got %v", err)
	}
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	under, err := newPoolFileLock(filepath.Join(blocker, "sub"), "https://example.invalid/fabrikam")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := under.Acquire(context.Background()); err == nil {
		t.Error("a lock directory that cannot be created must be an error")
	}
}

func TestPoolStandingDir(t *testing.T) {
	t.Setenv(ProjectPoolStateEnvVar, "/somewhere/pool-state")
	if dir, err := poolStandingDir(); err != nil || dir != "/somewhere/pool-state" {
		t.Fatalf("with the variable: %q, %v", dir, err)
	}
	t.Setenv(ProjectPoolStateEnvVar, "")
	t.Setenv("XDG_CACHE_HOME", "/cache")
	t.Setenv("HOME", "/home/nobody")
	dir, err := poolStandingDir()
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join("/cache", poolDefaultStateDirName) {
		t.Fatalf("default dir = %q, want one fixed directory under the user cache directory", dir)
	}
}
