package testutils

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOrgResourceLock_holdersTakeTurns(t *testing.T) {
	dir := t.TempDir()
	const org = "https://example.invalid/fabrikam"
	release, err := acquireOrgResourceLock(context.Background(), dir, org, "ext-one")
	if err != nil {
		t.Fatal(err)
	}
	blocked, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	if _, err := acquireOrgResourceLock(blocked, dir, org+"/", "ext-one"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a second holder = %v, want to wait until its context ends", err)
	}
	release()
	release() // idempotent
	again, err := acquireOrgResourceLock(context.Background(), dir, org, "ext-one")
	if err != nil {
		t.Fatalf("the lock must be free after the release: %v", err)
	}
	again()
}

func TestOrgResourceLock_keysAreIndependent(t *testing.T) {
	dir := t.TempDir()
	const org = "https://example.invalid/fabrikam"
	a, err := acquireOrgResourceLock(context.Background(), dir, org, "one")
	if err != nil {
		t.Fatal(err)
	}
	defer a()
	b, err := acquireOrgResourceLock(context.Background(), dir, org, "two")
	if err != nil {
		t.Fatalf("another key must not wait: %v", err)
	}
	b()
}

func TestOrgResourceLock_doesNotCollideWithThePoolLock(t *testing.T) {
	dir := t.TempDir()
	const org = "https://example.invalid/fabrikam"
	pool, err := newPoolFileLock(dir, org)
	if err != nil {
		t.Fatal(err)
	}
	path, err := orgResourceLockPath(dir, org, "standing")
	if err != nil {
		t.Fatal(err)
	}
	if path == pool.path {
		t.Fatal("a resource lock must not share the standing-range lock file")
	}
}

func TestOrgResourceLockPath(t *testing.T) {
	dir := t.TempDir()
	a, errA := orgResourceLockPath(dir, "https://dev.azure.com/fabrikam", "ext")
	b, errB := orgResourceLockPath(dir, "https://dev.azure.com/contoso", "ext")
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	if a == b {
		t.Fatal("two organisations must not share a lock")
	}
	if base := filepath.Base(a); strings.Contains(base, "fabrikam") || strings.Contains(base, "azure") {
		t.Errorf("lock file name %q carries the organisation", base)
	}
	for name, args := range map[string][3]string{
		"empty dir": {"", "https://x.invalid/o", "ext"},
		"empty org": {dir, "", "ext"},
		"empty key": {dir, "https://x.invalid/o", ""},
		"path key":  {dir, "https://x.invalid/o", "../ext"},
		"upper key": {dir, "https://x.invalid/o", "Ext"},
	} {
		if _, err := orgResourceLockPath(args[0], args[1], args[2]); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
