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

func eventuallyGone(timeout, interval time.Duration, check func() error) error {
	err := retry.Retry(context.Background(), retry.Options{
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
