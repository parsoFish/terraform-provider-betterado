package testplan

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// The test settings singletons (result retention, flaky settings) propagate
// asynchronously: a read straight after the write can still return the old values.
// testSingletonSettle polls until the service reports every value that was sent, on
// testSingletonSettleReads reads in a row, for at most the settle timeout.
var (
	testSingletonSettleTimeout  = 45 * time.Second
	testSingletonSettleInterval = time.Second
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
	deadline := time.Now().Add(testSingletonSettleTimeout)
	var last *T
	agreeing := 0
	for {
		got, err := read(ctx)
		if err != nil {
			return last, fmt.Errorf("reading the %s after writing it: %w", what, err)
		}
		last = got
		pending := unapplied(got)
		if len(pending) == 0 {
			agreeing++
			if agreeing >= testSingletonSettleReads {
				return got, nil
			}
		} else {
			agreeing = 0
		}
		if !time.Now().Before(deadline) {
			if len(pending) == 0 {
				return last, fmt.Errorf("the service kept changing the %s for %s after it was written", what, testSingletonSettleTimeout)
			}
			return last, fmt.Errorf("the service did not apply %s of the %s within %s", strings.Join(pending, ", "), what, testSingletonSettleTimeout)
		}
		select {
		case <-ctx.Done():
			return last, ctx.Err()
		case <-time.After(testSingletonSettleInterval):
		}
	}
}
