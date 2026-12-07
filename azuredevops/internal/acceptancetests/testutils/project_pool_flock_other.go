//go:build !(linux || darwin)

package testutils

import (
	"context"
	"errors"
)

// errPoolLockUnsupported says the platform has no flock.
var errPoolLockUnsupported = errors.New("file locks are not supported on this platform")

// poolFlock has no implementation off linux and darwin: the pool's runs are
// supported on one Linux machine (see project_pool.go).
func poolFlock(context.Context, string) (func(), error) {
	return nil, errPoolLockUnsupported
}
