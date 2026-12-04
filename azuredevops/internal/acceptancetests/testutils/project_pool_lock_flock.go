//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package testutils

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"syscall"
	"time"
)

// poolFileLock takes an exclusive advisory lock (flock) on path, creating the file when
// it does not exist, and polls until it gets it or ctx ends. A blocking flock cannot be
// cancelled, hence the polling. The returned function releases the lock.
func poolFileLock(ctx context.Context, path string, poll time.Duration) (func(), error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // a test-only lock file the operator names
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) //nolint:gosec // a file descriptor fits an int
		if err == nil {
			return func() {
				if err := syscall.Flock(int(file.Fd()), syscall.LOCK_UN); err != nil { //nolint:gosec // as above
					log.Printf("[pool] releasing the lock on %s: %v", path, err)
				}
				if err := file.Close(); err != nil {
					log.Printf("[pool] closing %s: %v", path, err)
				}
			}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			closeErr := file.Close()
			return nil, errors.Join(fmt.Errorf("locking %s: %w", path, err), closeErr)
		}
		timer := time.NewTimer(poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			closeErr := file.Close()
			return nil, errors.Join(ctx.Err(), closeErr)
		case <-timer.C:
		}
	}
}
