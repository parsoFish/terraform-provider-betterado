package retry

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// shortGrace shortens the grace period an in-flight refresh gets after the
// timeout, for the length of one test.
func shortGrace(t *testing.T, d time.Duration) {
	t.Helper()
	previous := refreshGracePeriod
	refreshGracePeriod = d
	t.Cleanup(func() { refreshGracePeriod = previous })
}

// hang returns a channel a refresh can block on; it is released when the test ends,
// so the abandoned refresh goroutine does not outlive it.
func hang(t *testing.T) chan struct{} {
	t.Helper()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	return release
}

func TestWaitForStateContext_aRefreshThatNeverReturnsEndsAtTimeoutPlusGrace(t *testing.T) {
	shortGrace(t, 150*time.Millisecond)
	release := hang(t)
	conf := &StateChangeConf{
		Pending: []string{"Waiting"},
		Target:  []string{"Done"},
		Timeout: 50 * time.Millisecond,
		Refresh: func() (interface{}, string, error) {
			<-release
			return "x", "Done", nil
		},
	}
	started := time.Now()

	got, err := conf.WaitForStateContext(context.Background())

	elapsed := time.Since(started)
	var timeout *TimeoutError
	require.ErrorAs(t, err, &timeout)
	require.Nil(t, got)
	require.GreaterOrEqual(t, elapsed, 190*time.Millisecond)
	require.Less(t, elapsed, 2*time.Second)
}

func TestWaitForStateContext_aSlowRefreshThatReachesTheTargetInsideTheGraceCounts(t *testing.T) {
	shortGrace(t, 2*time.Second)
	conf := &StateChangeConf{
		Pending: []string{"Waiting"},
		Target:  []string{"Done"},
		Timeout: 30 * time.Millisecond,
		Refresh: func() (interface{}, string, error) {
			time.Sleep(150 * time.Millisecond)
			return "final", "Done", nil
		},
	}

	got, err := conf.WaitForStateContext(context.Background())

	require.NoError(t, err)
	require.Equal(t, "final", got)
}

func TestWaitForStateContext_aSlowRefreshThatIsStillPendingIsATimeoutWithItsState(t *testing.T) {
	shortGrace(t, 2*time.Second)
	conf := &StateChangeConf{
		Pending: []string{"Waiting"},
		Target:  []string{"Done"},
		Timeout: 30 * time.Millisecond,
		Refresh: func() (interface{}, string, error) {
			time.Sleep(150 * time.Millisecond)
			return "x", "Waiting", nil
		},
	}
	started := time.Now()

	got, err := conf.WaitForStateContext(context.Background())

	var timeout *TimeoutError
	require.ErrorAs(t, err, &timeout)
	require.Nil(t, got)
	require.Equal(t, "Waiting", timeout.LastState)
	// It returned when the refresh did, not when the grace period ran out.
	require.Less(t, time.Since(started), time.Second)
}

func TestWaitForStateContext_aSlowRefreshThatFailsIsATimeoutWrappingTheError(t *testing.T) {
	shortGrace(t, 2*time.Second)
	boom := errors.New("boom")
	conf := &StateChangeConf{
		Pending: []string{"Waiting"},
		Target:  []string{"Done"},
		Timeout: 30 * time.Millisecond,
		Refresh: func() (interface{}, string, error) {
			time.Sleep(150 * time.Millisecond)
			return "partial", "", boom
		},
	}

	got, err := conf.WaitForStateContext(context.Background())

	var timeout *TimeoutError
	require.ErrorAs(t, err, &timeout)
	require.ErrorIs(t, err, boom)
	require.Nil(t, got)
}

func TestWaitForStateContext_aSlowRefreshInAnUnexpectedStateIsATimeoutWrappingIt(t *testing.T) {
	shortGrace(t, 2*time.Second)
	conf := &StateChangeConf{
		Pending: []string{"Waiting"},
		Target:  []string{"Done"},
		Timeout: 30 * time.Millisecond,
		Refresh: func() (interface{}, string, error) {
			time.Sleep(150 * time.Millisecond)
			return "x", "Exploded", nil
		},
	}

	got, err := conf.WaitForStateContext(context.Background())

	var timeout *TimeoutError
	var unexpected *UnexpectedStateError
	require.ErrorAs(t, err, &timeout)
	require.ErrorAs(t, err, &unexpected)
	require.Equal(t, "Exploded", unexpected.State)
	require.Nil(t, got)
}

func TestWaitForStateContext_cancellationDuringARefreshReturnsAtOnce(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	release := hang(t)
	conf := &StateChangeConf{
		Pending: []string{"Waiting"},
		Target:  []string{"Done"},
		Timeout: time.Minute,
		Refresh: func() (interface{}, string, error) {
			<-release
			return "x", "Done", nil
		},
	}
	time.AfterFunc(50*time.Millisecond, cancel)
	started := time.Now()

	got, err := conf.WaitForStateContext(ctx)

	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, got)
	require.Less(t, time.Since(started), time.Second)
}

func TestWaitForStateContext_cancellationBeatsARefreshThatWouldHaveReachedTheTarget(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	conf := &StateChangeConf{
		Target:  []string{"Done"},
		Timeout: time.Minute,
		Refresh: func() (interface{}, string, error) {
			time.Sleep(400 * time.Millisecond)
			return "x", "Done", nil
		},
	}
	time.AfterFunc(50*time.Millisecond, cancel)
	started := time.Now()

	_, err := conf.WaitForStateContext(ctx)

	require.ErrorIs(t, err, context.Canceled)
	require.Less(t, time.Since(started), 300*time.Millisecond)
}

func TestWaitForStateContext_aContextCancelledBeforeTheWaitNeverCallsRefresh(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := make(chan struct{}, 1)
	conf := &StateChangeConf{
		Target:  []string{"Done"},
		Timeout: time.Minute,
		Refresh: func() (interface{}, string, error) {
			called <- struct{}{}
			return "x", "Done", nil
		},
	}

	_, err := conf.WaitForStateContext(ctx)

	require.ErrorIs(t, err, context.Canceled)
	require.Empty(t, called)
}

func TestRetryContext_aFunctionThatNeverReturnsEndsAtTimeoutPlusGrace(t *testing.T) {
	shortGrace(t, 150*time.Millisecond)
	release := hang(t)
	started := time.Now()

	err := RetryContext(context.Background(), 50*time.Millisecond, func() *RetryError {
		<-release
		return nil
	})

	var timeout *TimeoutError
	require.ErrorAs(t, err, &timeout)
	require.GreaterOrEqual(t, time.Since(started), 190*time.Millisecond)
	require.Less(t, time.Since(started), 2*time.Second)
}

func TestRetryContext_aHangAfterARetryableErrorReturnsThatError(t *testing.T) {
	shortGrace(t, 100*time.Millisecond)
	release := hang(t)
	busy := errors.New("busy")
	calls := 0

	err := RetryContext(context.Background(), 700*time.Millisecond, func() *RetryError {
		calls++
		if calls == 1 {
			return RetryableError(busy)
		}
		<-release
		return nil
	})

	require.ErrorIs(t, err, busy)
}

func TestRetryContext_aSlowAttemptThatSucceedsInsideTheGraceCounts(t *testing.T) {
	shortGrace(t, 2*time.Second)

	err := RetryContext(context.Background(), 30*time.Millisecond, func() *RetryError {
		time.Sleep(150 * time.Millisecond)
		return nil
	})

	require.NoError(t, err)
}

func TestRetryContext_aSlowAttemptThatFailsInsideTheGraceReturnsItsError(t *testing.T) {
	shortGrace(t, 2*time.Second)
	busy := errors.New("busy")
	fatal := errors.New("fatal")

	err := RetryContext(context.Background(), 30*time.Millisecond, func() *RetryError {
		time.Sleep(150 * time.Millisecond)
		return RetryableError(busy)
	})
	require.ErrorIs(t, err, busy)

	err = RetryContext(context.Background(), 30*time.Millisecond, func() *RetryError {
		time.Sleep(150 * time.Millisecond)
		return NonRetryableError(fatal)
	})
	require.ErrorIs(t, err, fatal)
}

func TestRetryContext_cancellationDuringAnAttemptReturnsAtOnce(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	release := hang(t)
	time.AfterFunc(50*time.Millisecond, cancel)
	started := time.Now()

	err := RetryContext(ctx, time.Minute, func() *RetryError {
		<-release
		return nil
	})

	require.ErrorIs(t, err, context.Canceled)
	require.Less(t, time.Since(started), time.Second)
}
