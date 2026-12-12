package testutils

// The cross-process lock of the standing project range (see project_pool.go): an
// flock(2) on one file per organisation in one fixed per-user directory (poolLockDir). It is held only
// while a standing project is picked and renamed (or while a free standing name is
// picked and the project is renamed to it), never across a test.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// poolLockPollInterval is how often a waiter retries a lock another process holds.
	poolLockPollInterval = 50 * time.Millisecond
	// poolLockWait bounds the wait for a lock another process holds, whatever the caller's context
	// allows: longer than the lease wait that callers bound it with, so their deadline is what ends it.
	poolLockWait = 15 * time.Minute
	// poolLockFileMode keeps the lock file private to the user.
	poolLockFileMode = 0o600
	// poolDefaultStateDirName is the directory under os.UserCacheDir() that holds the lock files.
	poolDefaultStateDirName = "betterado-acc-pool"
	// poolOrgHashLength is how many hex characters of the organisation's hash name its lock file.
	poolOrgHashLength = 12
)

// poolFileLock is the lock file of one organisation.
type poolFileLock struct {
	path string
}

// poolLockDir returns the one directory the lock files live in: poolDefaultStateDirName
// under the user's cache directory (os.UserCacheDir). It does not follow
// AZDO_TEST_PROJECT_POOL_STATE: two runs that differ on that variable must still
// exclude each other on the same organisation.
func poolLockDir() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("project pool: no lock directory: the user cache directory is unknown: %w", err)
	}
	return filepath.Join(cache, poolDefaultStateDirName), nil
}

// poolLockFileName names the lock file of an organisation by a hash of its URL, so the
// file name carries no organisation name and two organisations never share a lock.
func poolLockFileName(orgURL string) string {
	return "standing-" + poolOrgHash(orgURL) + ".lock"
}

// poolOrgHash is the short hash of an organisation URL that names its lock files; URLs that
// differ only in case, spaces or a trailing slash give the same hash.
func poolOrgHash(orgURL string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimRight(strings.TrimSpace(orgURL), "/"))))
	return hex.EncodeToString(sum[:])[:poolOrgHashLength]
}

// newPoolFileLock returns the lock of the organisation in dir. It creates nothing yet.
func newPoolFileLock(dir, orgURL string) (*poolFileLock, error) {
	if dir == "" {
		return nil, errors.New("project pool: the lock directory is empty")
	}
	if strings.TrimSpace(orgURL) == "" {
		return nil, errors.New("project pool: the organisation URL is empty, so there is no per-organisation lock")
	}
	return &poolFileLock{path: filepath.Join(dir, poolLockFileName(orgURL))}, nil
}

// Acquire waits for the lock, or for ctx to end, and returns the function that
// releases it (safe to call more than once). On any error nothing is held.
func (l *poolFileLock) Acquire(ctx context.Context) (func(), error) {
	if l == nil {
		return nil, errors.New("project pool: no lock")
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("project pool: waiting for the standing-range lock: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(l.path), poolStateDirMode); err != nil {
		return nil, fmt.Errorf("project pool: creating the lock directory: %w", err)
	}
	return poolFlock(ctx, l.path)
}
