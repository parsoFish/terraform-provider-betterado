//go:build linux || darwin

package testutils

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"syscall"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// poolFlock takes an exclusive flock on path, polling so a context that ends stops
// the wait. Every call opens the file itself, so holders in one process exclude each
// other as well as holders in other processes.
func poolFlock(ctx context.Context, path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, poolLockFileMode)
	if err != nil {
		return nil, fmt.Errorf("project pool: opening the lock file: %w", err)
	}
	// A lock another process holds is waited for until ctx ends (the caller bounds ctx).
	err = retry.Retry(ctx, retry.Options{
		What:      "the standing-range lock",
		Timeout:   poolLockWait,
		Interval:  poolLockPollInterval,
		Retryable: func(err error) bool { return errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EINTR) },
	}, func(context.Context) error {
		return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) //nolint:gosec // a file descriptor, not a size
	})
	if err != nil {
		closeErr := f.Close()
		if ctx.Err() != nil {
			return nil, errors.Join(fmt.Errorf("project pool: waiting for the standing-range lock: %w", err), closeErr)
		}
		return nil, errors.Join(fmt.Errorf("project pool: locking %s: %w", path, err), closeErr)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			// Closing the descriptor drops the lock.
			if err := f.Close(); err != nil {
				log.Printf("[pool] closing the lock file %s: %v", path, err)
			}
		})
	}, nil
}
