package testplan

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// The test settings singletons (result retention, flaky settings) propagate
// asynchronously: a read straight after the write can still return the old values.
// testSingletonSettle polls until the service reports every value that was sent, on
// testSingletonSettleReads reads in a row, for at most the settle timeout.
var (
	testSingletonSettleTimeout  time.Duration // zero: the retry package's default
	testSingletonSettleInterval time.Duration
)

const testSingletonSettleReads = 2

// testSingletonPrivateStore is the part of the framework's private state the
// singleton resources use (satisfied by a request's and a response's Private).
type testSingletonPrivateStore interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

// testSingletonAfterWriteError marks an error that happened after the service accepted the
// write: the setting is changed, whatever the error says.
type testSingletonAfterWriteError struct{ err error }

func (e testSingletonAfterWriteError) Error() string { return e.err.Error() }
func (e testSingletonAfterWriteError) Unwrap() error { return e.err }

// testSingletonWriteAccepted reports whether err came after the write was accepted.
func testSingletonWriteAccepted(err error) bool {
	var after testSingletonAfterWriteError
	return errors.As(err, &after)
}

// testSingletonSettle calls read until unapplied reports nothing left to wait for. It
// returns the last reading with an error on a timeout or a failed read, so the caller
// can record what the service holds.
func testSingletonSettle[T any](ctx context.Context, what string, read func(context.Context) (*T, error), unapplied func(*T) []string) (*T, error) {
	last, err := testSingletonPoll(ctx, what, read, unapplied)
	if err != nil {
		// Settling only starts once the write was accepted.
		err = testSingletonAfterWriteError{err: err}
	}
	return last, err
}

func testSingletonPoll[T any](ctx context.Context, what string, read func(context.Context) (*T, error), unapplied func(*T) []string) (*T, error) {
	var last *T
	got, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("the service to apply the %s", what),
		Timeout:  testSingletonSettleTimeout,
		Interval: testSingletonSettleInterval,
		Stable:   testSingletonSettleReads,
	}, func(ctx context.Context) (*T, bool, error) {
		got, err := read(ctx)
		if err != nil {
			return last, false, fmt.Errorf("reading the %s after writing it: %w", what, err)
		}
		last = got
		return got, len(unapplied(got)) == 0, nil
	})
	if err != nil {
		var timeout *retry.TimeoutError
		if errors.As(err, &timeout) && !errors.Is(err, context.DeadlineExceeded) {
			if pending := unapplied(last); len(pending) > 0 {
				return last, fmt.Errorf("the service did not apply %s of the %s within %s", strings.Join(pending, ", "), what, timeout.Timeout)
			}
			return last, fmt.Errorf("the service kept changing the %s for %s after it was written", what, timeout.Timeout)
		}
		return last, err
	}
	return got, nil
}
