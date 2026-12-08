package retry

import (
	"context"
	"errors"
	"time"
)

// retryMinTimeout is the shortest pause between attempts of RetryContext.
const retryMinTimeout = 500 * time.Millisecond

// RetryFunc is the function RetryContext calls until it succeeds.
type RetryFunc func() *RetryError

// RetryError is what a RetryFunc returns on failure. It forces the caller to
// choose whether the failure is worth another attempt.
type RetryError struct {
	Err       error
	Retryable bool
}

func (e *RetryError) Unwrap() error { return e.Err }

// RetryableError marks err as worth retrying. A nil err is a programming error:
// it becomes a non-retryable error saying so.
func RetryableError(err error) *RetryError {
	if err == nil {
		return &RetryError{Err: errors.New("empty retryable error received: this is a bug in the provider and should be reported")}
	}
	return &RetryError{Err: err, Retryable: true}
}

// NonRetryableError marks err as final. A nil err is a programming error: it
// becomes a non-retryable error saying so.
func NonRetryableError(err error) *RetryError {
	if err == nil {
		return &RetryError{Err: errors.New("empty non-retryable error received: this is a bug in the provider and should be reported")}
	}
	return &RetryError{Err: err}
}

// RetryContext calls f until it returns nil, returns a non-retryable error,
// timeout passes or ctx is done. Attempts are spaced like a StateChangeConf
// with a half-second minimum, and f runs under the same rules as a refresh (see
// the package documentation): an attempt still running at the timeout gets the
// grace period, and a cancelled ctx returns at once. The error returned is f's
// last error when there was one, and the wait's own error (timeout,
// cancellation) otherwise.
func RetryContext(ctx context.Context, timeout time.Duration, f RetryFunc) error {
	const (
		retrying = "retryableerror"
		success  = "success"
		quit     = "quit"
	)

	conf := &StateChangeConf{
		Pending:    []string{retrying},
		Target:     []string{success},
		Timeout:    timeout,
		MinTimeout: retryMinTimeout,
		// A retryable error travels as the refresh's result, so the waiter has it
		// whatever happens to the attempt that produced it.
		Refresh: func() (interface{}, string, error) {
			rerr := f()
			if rerr == nil {
				return 42, success, nil
			}
			if rerr.Retryable {
				return rerr.Err, retrying, nil
			}
			return nil, quit, &attemptError{err: rerr.Err}
		},
	}

	_, lastRetryable, waitErr := conf.wait(ctx)
	if waitErr == nil {
		return nil
	}
	// An attempt's non-retryable error ended the wait, directly or inside a TimeoutError.
	var failed *attemptError
	if errors.As(waitErr, &failed) {
		return failed.err
	}
	if lastErr, ok := lastRetryable.(error); ok {
		return lastErr
	}
	return waitErr
}

// attemptError carries a non-retryable error out of the wait so RetryContext can
// tell it from the wait's own errors.
type attemptError struct{ err error }

func (e *attemptError) Error() string { return e.err.Error() }

func (e *attemptError) Unwrap() error { return e.err }
