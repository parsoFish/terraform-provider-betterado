package retry

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRetryContext_aSuccessIsNotRepeated(t *testing.T) {
	var calls int32

	err := RetryContext(context.Background(), time.Second, func() *RetryError {
		atomic.AddInt32(&calls, 1)
		return nil
	})

	require.NoError(t, err)
	require.Equal(t, int32(1), atomic.LoadInt32(&calls))
}

func TestRetryContext_aNonRetryableErrorEndsItAtOnce(t *testing.T) {
	boom := errors.New("boom")
	var calls int32

	err := RetryContext(context.Background(), time.Minute, func() *RetryError {
		atomic.AddInt32(&calls, 1)
		return NonRetryableError(boom)
	})

	require.ErrorIs(t, err, boom)
	require.Equal(t, int32(1), atomic.LoadInt32(&calls))
}

func TestRetryContext_aRetryableErrorIsRetriedUntilItSucceeds(t *testing.T) {
	var calls int32
	started := time.Now()

	err := RetryContext(context.Background(), time.Minute, func() *RetryError {
		if atomic.AddInt32(&calls, 1) < 2 {
			return RetryableError(errors.New("busy"))
		}
		return nil
	})

	require.NoError(t, err)
	require.Equal(t, int32(2), atomic.LoadInt32(&calls))
	// The first retry waits the half second minimum the SDK helper used.
	require.GreaterOrEqual(t, time.Since(started), 450*time.Millisecond)
}

func TestRetryContext_timingOutReturnsTheLastRetryableError(t *testing.T) {
	busy := errors.New("busy")

	err := RetryContext(context.Background(), 40*time.Millisecond, func() *RetryError {
		return RetryableError(busy)
	})

	require.ErrorIs(t, err, busy)
}

func TestRetryContext_aCancelledContextReturnsTheLastErrorOrItsOwn(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := RetryContext(ctx, time.Minute, func() *RetryError { return nil })
	require.ErrorIs(t, err, context.Canceled)

	busy := errors.New("busy")
	// Cancelled while waiting to retry: the last attempt's error comes back.
	ctx2, cancel2 := context.WithCancel(context.Background())
	time.AfterFunc(150*time.Millisecond, cancel2)
	err = RetryContext(ctx2, time.Minute, func() *RetryError {
		return RetryableError(busy)
	})
	require.ErrorIs(t, err, busy)
}

func TestRetryableError_nilIsAProgrammingErrorAndNotRetried(t *testing.T) {
	for name, build := range map[string]func(error) *RetryError{
		"retryable":     RetryableError,
		"non-retryable": NonRetryableError,
	} {
		t.Run(name, func(t *testing.T) {
			got := build(nil)
			require.NotNil(t, got.Err)
			require.False(t, got.Retryable)
			require.Contains(t, got.Err.Error(), "empty")
		})
	}
}

func TestRetryError_unwraps(t *testing.T) {
	inner := errors.New("inner")
	require.Same(t, inner, RetryableError(inner).Unwrap())
}
