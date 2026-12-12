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

// orgResourceLockWait bounds the wait for another test's hold: longer than a test that holds
// the lock takes, short enough to fail before the test binary's own timeout.
const orgResourceLockWait = 12 * time.Minute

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
