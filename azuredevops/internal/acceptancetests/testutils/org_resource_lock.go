package testutils

// A lock for one organisation-wide resource (an installed extension, a setting) that tests
// in different processes would otherwise change under each other. It is the pool's flock
// (project_pool_flock.go) on a file of its own in the same per-user directory.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

// orgResourceLockWait bounds the wait for another test's hold. The lock is not fair: a process
// that runs several holders in a row can take it again before a waiter looks, so the bound is
// longer than all the holders of the suite together take (about 25 minutes for
// LockSharedObjects), and short enough to fail before the test binary's own timeout.
const orgResourceLockWait = 35 * time.Minute

// sharedObjectsKey is the one lock key of LockSharedObjects.
const sharedObjectsKey = "shared-objects"

var orgResourceKeyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// orgResourceLockPath names the lock file of key in dir for the organisation.
func orgResourceLockPath(dir, orgURL, key string) (string, error) {
	if dir == "" {
		return "", errors.New("org resource lock: the lock directory is empty")
	}
	if orgURL == "" {
		return "", errors.New("org resource lock: the organisation URL is empty, so there is no per-organisation lock")
	}
	if !orgResourceKeyPattern.MatchString(key) {
		return "", fmt.Errorf("org resource lock: key %q must be lower-case letters, digits, '-' or '_'", key)
	}
	return filepath.Join(dir, "resource-"+key+"-"+poolOrgHash(orgURL)+".lock"), nil
}

// acquireOrgResourceLock waits for the lock of key until ctx ends and returns its release.
func acquireOrgResourceLock(ctx context.Context, dir, orgURL, key string) (func(), error) {
	path, err := orgResourceLockPath(dir, orgURL, key)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, poolStateDirMode); err != nil {
		return nil, fmt.Errorf("org resource lock: creating the lock directory: %w", err)
	}
	return poolFlock(ctx, path)
}

// LockOrgResource takes the cross-process lock of one organisation-wide resource and holds
// it until the test's cleanups have run; register cleanups that must run under the lock
// after calling it (cleanups run last in, first out). It waits a bounded time for another
// test's hold and fails the test if it cannot get the lock.
func LockOrgResource(t *testing.T, key string) {
	t.Helper()
	dir, err := poolLockDir()
	if err != nil {
		t.Fatalf("LockOrgResource(%s): %v", key, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), orgResourceLockWait)
	defer cancel()
	release, err := acquireOrgResourceLock(ctx, dir, os.Getenv("AZDO_ORG_SERVICE_URL"), key)
	if err != nil {
		t.Fatalf("LockOrgResource(%s): %v", key, err)
	}
	t.Cleanup(release)
}

// LockSharedObjects makes a test that uses resource.Test run alone among all such tests, in
// every process of the run, until its cleanups have run. Those are the tests that change, or
// compare at two moments, an object that exists once: a setting of the organisation, of the
// fixture project or of its default team. resource.Test orders tests only inside one process,
// and scripts/testacc.sh runs several.
//
// Call it as the first statement, before anything reads the value to put back. Never call it
// in a test that uses resource.ParallelTest: it would hold the lock while it is paused.
// TestSerialTestsLockSharedObjects checks both.
func LockSharedObjects(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		return // the test is about to skip: it touches nothing
	}
	LockOrgResource(t, sharedObjectsKey)
}
