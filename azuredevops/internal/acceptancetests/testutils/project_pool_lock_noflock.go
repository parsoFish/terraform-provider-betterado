//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly)

package testutils

import (
	"context"
	"errors"
	"time"
)

// poolFileLock is not available on this platform: a lock file named by
// PoolLockEnvVar is refused rather than ignored.
func poolFileLock(context.Context, string, time.Duration) (func(), error) {
	return nil, errors.New("a pool lock file needs flock, which this platform does not have: unset " + PoolLockEnvVar)
}
