package testutils

import (
	"context"
	"errors"
	"time"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// goneTimeout and goneInterval bound how long a destroy check waits for the service
// to stop serving an object it has already deleted.
const (
	goneTimeout  = 45 * time.Second
	goneInterval = 3 * time.Second
)

// EventuallyGone runs a destroy check until it returns nil or the timeout passes,
// and returns the check's last error. Azure DevOps is eventually consistent after a
// delete: a GET issued straight after a successful DELETE can still return the
// object for a few seconds, so a CheckDestroy that looks once fails at random.
// The check returns nil when the object is gone and an error while it still exists.
func EventuallyGone(check func() error) error {
	return eventuallyGone(goneTimeout, goneInterval, check)
}

// EventuallyReadsBack is EventuallyGone for a read-back after a write: a GET issued
// straight after an update can be answered by a replica that still has the old value, so
// a check that looks once fails at random. check returns nil once the value is the one
// written and an error that says what was read while it is not; the last error is returned
// when the bound passes.
func EventuallyReadsBack(check func() error) error {
	return eventuallyGone(goneTimeout, goneInterval, check)
}

func eventuallyGone(timeout, interval time.Duration, check func() error) error {
	err := retry.Retry(checkContext(), retry.Options{
		What:      "the deleted object to stop being served",
		Timeout:   timeout,
		Interval:  interval,
		Retryable: func(error) bool { return true },
	}, func(context.Context) error { return check() })
	// A check that never passed returns its own last error, not the wait's.
	var timedOut *retry.TimeoutError
	if errors.As(err, &timedOut) && timedOut.LastError != nil {
		return timedOut.LastError
	}
	return err
}
