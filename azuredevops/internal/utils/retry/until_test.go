package retry

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// quick is a fixed pause short enough for a test.
const quick = time.Millisecond

func quickOptions(what string) Options {
	return Options{What: what, Timeout: time.Second, Interval: quick}
}

func TestUntil_aCheckThatHoldsAtOnceIsCalledOnce(t *testing.T) {
	var calls int32

	err := Until(context.Background(), quickOptions("x"), func(context.Context) (bool, error) {
		atomic.AddInt32(&calls, 1)
		return true, nil
	})

	require.NoError(t, err)
	require.Equal(t, int32(1), atomic.LoadInt32(&calls))
}

func TestUntil_keepsPollingUntilTheCheckHolds(t *testing.T) {
	var calls int32

	err := Until(context.Background(), quickOptions("x"), func(context.Context) (bool, error) {
		return atomic.AddInt32(&calls, 1) == 3, nil
	})

	require.NoError(t, err)
	require.Equal(t, int32(3), atomic.LoadInt32(&calls))
}

func TestUntil_aFatalErrorEndsTheWaitAtOnceAndIsReturnedAsIs(t *testing.T) {
	boom := errors.New("boom")
	var calls int32

	err := Until(context.Background(), quickOptions("x"), func(context.Context) (bool, error) {
		atomic.AddInt32(&calls, 1)
		return false, boom
	})

	require.Same(t, boom, err)
	require.Equal(t, int32(1), atomic.LoadInt32(&calls))
}

func TestUntil_aRetryableErrorIsPolledThroughAndTheOtherIsFatal(t *testing.T) {
	busy, boom := errors.New("busy"), errors.New("boom")
	var calls int32
	o := quickOptions("x")
	o.Retryable = func(err error) bool { return errors.Is(err, busy) }

	err := Until(context.Background(), o, func(context.Context) (bool, error) {
		switch atomic.AddInt32(&calls, 1) {
		case 1, 2:
			return false, busy
		case 3:
			return true, nil
		}
		return false, boom
	})

	require.NoError(t, err)
	require.Equal(t, int32(3), atomic.LoadInt32(&calls))

	err = Until(context.Background(), o, func(context.Context) (bool, error) { return false, boom })
	require.ErrorIs(t, err, boom)
}

func TestUntil_aTimeoutIsATimeoutErrorThatNamesWhatWasAwaitedAndTheLastRetryableError(t *testing.T) {
	busy := errors.New("busy")
	o := Options{
		What: "the widget to settle", Timeout: 30 * time.Millisecond, Interval: quick,
		Retryable: func(error) bool { return true },
	}

	err := Until(context.Background(), o, func(context.Context) (bool, error) { return false, busy })

	var timeout *TimeoutError
	require.ErrorAs(t, err, &timeout)
	require.Equal(t, "the widget to settle", timeout.What)
	require.Equal(t, 30*time.Millisecond, timeout.Timeout)
	require.ErrorIs(t, err, busy)
	require.Contains(t, err.Error(), "timed out after 30ms waiting for the widget to settle")
}

func TestUntilDiff_theTimeoutNamesWhatWasStillDifferent(t *testing.T) {
	o := Options{What: "the list to show the write", Timeout: 30 * time.Millisecond, Interval: quick}

	err := UntilDiff(context.Background(), o, func(context.Context) (string, error) { return "name is still old", nil })

	var timeout *TimeoutError
	require.ErrorAs(t, err, &timeout)
	require.Equal(t, "name is still old", timeout.LastState)
	require.Contains(t, err.Error(), "name is still old")
}

func TestUntilDiff_anEmptyDifferenceIsSettled(t *testing.T) {
	var calls int32

	err := UntilDiff(context.Background(), quickOptions("x"), func(context.Context) (string, error) {
		if atomic.AddInt32(&calls, 1) < 2 {
			return "still old", nil
		}
		return "", nil
	})

	require.NoError(t, err)
	require.Equal(t, int32(2), atomic.LoadInt32(&calls))
}

func TestUntil_stableNeedsThatManyHoldsInARow(t *testing.T) {
	results := []bool{true, false, true, true, true}
	var calls int32
	o := quickOptions("x")
	o.Stable = 3

	err := Until(context.Background(), o, func(context.Context) (bool, error) {
		return results[atomic.AddInt32(&calls, 1)-1], nil
	})

	require.NoError(t, err)
	require.Equal(t, int32(5), atomic.LoadInt32(&calls), "the streak restarts after the false read")
}

func TestUntil_aCancelledContextEndsTheWaitWithItsErrorAndNamesWhatWasAwaited(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	o := quickOptions("the widget")

	err := Until(ctx, o, func(context.Context) (bool, error) {
		cancel()
		return false, nil
	})

	require.ErrorIs(t, err, context.Canceled)
	require.Contains(t, err.Error(), "the widget")
	var timeout *TimeoutError
	require.False(t, errors.As(err, &timeout), "a cancellation is not a timeout")
}

func TestUntil_aContextCancelledBeforeTheWaitEndsItAfterTheFirstRead(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var calls int32

	err := Until(ctx, quickOptions("x"), func(context.Context) (bool, error) {
		atomic.AddInt32(&calls, 1)
		return false, nil
	})

	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, int32(1), atomic.LoadInt32(&calls), "one read, which sees the cancelled context")
}

func TestUntil_theResourcesDeadlineShortensTheWait(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	o := Options{What: "x", Timeout: time.Minute, Interval: quick}
	started := time.Now()

	err := Until(ctx, o, func(context.Context) (bool, error) { return false, nil })

	var timeout *TimeoutError
	require.ErrorAs(t, err, &timeout, "the resource's own timeout is a timeout")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Contains(t, err.Error(), "stopped while waiting for x")
	require.Less(t, time.Since(started), 5*time.Second)
}

func TestUntil_theCheckRunsUnderTheWaitsDeadline(t *testing.T) {
	o := Options{What: "x", Timeout: 30 * time.Millisecond, Interval: quick}

	err := Until(context.Background(), o, func(ctx context.Context) (bool, error) {
		<-ctx.Done() // a read that hangs is cut at the timeout
		return false, ctx.Err()
	})

	var timeout *TimeoutError
	require.ErrorAs(t, err, &timeout)
}

func TestUntilValue_returnsTheValueOfTheCheckThatHeld(t *testing.T) {
	var calls int32

	got, err := UntilValue(context.Background(), quickOptions("x"), func(context.Context) (string, bool, error) {
		n := atomic.AddInt32(&calls, 1)
		return map[int32]string{1: "old", 2: "new"}[n], n == 2, nil
	})

	require.NoError(t, err)
	require.Equal(t, "new", got)
}

func TestUntilValue_aTimeoutReturnsTheLastValueRead(t *testing.T) {
	o := Options{What: "x", Timeout: 20 * time.Millisecond, Interval: quick}

	got, err := UntilValue(context.Background(), o, func(context.Context) (int, bool, error) { return 7, false, nil })

	require.True(t, IsTimeout(err))
	require.Equal(t, 7, got)
}

func TestUntilValue_aFatalErrorReturnsTheZeroValue(t *testing.T) {
	boom := errors.New("boom")
	var calls int32

	got, err := UntilValue(context.Background(), quickOptions("x"), func(context.Context) (int, bool, error) {
		if atomic.AddInt32(&calls, 1) == 1 {
			return 7, false, nil
		}
		return 9, false, boom
	})

	require.ErrorIs(t, err, boom)
	require.Zero(t, got)
}

func TestUntilGone_waitsForTheObjectToLeave(t *testing.T) {
	var calls int32

	err := UntilGone(context.Background(), quickOptions("the widget"), func(context.Context) (bool, error) {
		return atomic.AddInt32(&calls, 1) < 3, nil
	})

	require.NoError(t, err)
	require.Equal(t, int32(3), atomic.LoadInt32(&calls))
}

func TestUntilGone_anObjectStillServedIsATimeout(t *testing.T) {
	o := Options{What: "the widget to be gone", Timeout: 20 * time.Millisecond, Interval: quick}

	err := UntilGone(context.Background(), o, func(context.Context) (bool, error) { return true, nil })

	var timeout *TimeoutError
	require.ErrorAs(t, err, &timeout)
	require.Equal(t, "the widget to be gone", timeout.What)
}

func TestUntilState_endsOnATargetStateAndKeepsPollingOnAPendingOne(t *testing.T) {
	states := []string{"queued", "running", "done"}
	var calls int32

	err := UntilState(context.Background(), quickOptions("the run"), StateSet{Target: []string{"done"}, Pending: []string{"queued", "running"}},
		func(context.Context) (string, error) { return states[atomic.AddInt32(&calls, 1)-1], nil })

	require.NoError(t, err)
	require.Equal(t, int32(3), atomic.LoadInt32(&calls))
}

func TestUntilState_aStateOutsideTargetAndPendingIsAnUnexpectedStateError(t *testing.T) {
	err := UntilState(context.Background(), quickOptions("the run"), StateSet{Target: []string{"done"}, Pending: []string{"running"}},
		func(context.Context) (string, error) { return "failed", nil })

	var unexpected *UnexpectedStateError
	require.ErrorAs(t, err, &unexpected)
	require.Equal(t, "failed", unexpected.State)
}

func TestUntilState_withNoPendingListAnyOtherStateKeepsTheWaitGoing(t *testing.T) {
	var calls int32

	err := UntilState(context.Background(), quickOptions("the run"), StateSet{Target: []string{"done"}},
		func(context.Context) (string, error) {
			if atomic.AddInt32(&calls, 1) < 3 {
				return "whatever", nil
			}
			return "done", nil
		})

	require.NoError(t, err)
}

func TestUntilState_theTimeoutNamesTheTargetAndTheLastState(t *testing.T) {
	o := Options{What: "the run", Timeout: 20 * time.Millisecond, Interval: quick}

	err := UntilState(context.Background(), o, StateSet{Target: []string{"done"}},
		func(context.Context) (string, error) { return "running", nil })

	var timeout *TimeoutError
	require.ErrorAs(t, err, &timeout)
	require.Equal(t, "running", timeout.LastState)
	require.Equal(t, []string{"done"}, timeout.ExpectedState)
	require.Contains(t, err.Error(), "the run")
}

func TestUntilAgree_endsWhenTwoReadsInARowAgree(t *testing.T) {
	reads := []string{"a", "b", "b"}
	var calls int32

	got, err := UntilAgree(context.Background(), quickOptions("x"), func(context.Context) (string, error) {
		return reads[atomic.AddInt32(&calls, 1)-1], nil
	}, func(a, b string) bool { return a == b })

	require.NoError(t, err)
	require.Equal(t, "b", got)
	require.Equal(t, int32(3), atomic.LoadInt32(&calls))
}

func TestUntilAgree_stableAsksForMoreThanOneAgreeingPair(t *testing.T) {
	reads := []string{"old", "old", "new", "new", "new"}
	var calls int32
	o := quickOptions("x")
	o.Stable = 2

	got, err := UntilAgree(context.Background(), o, func(context.Context) (string, error) {
		return reads[atomic.AddInt32(&calls, 1)-1], nil
	}, func(a, b string) bool { return a == b })

	require.NoError(t, err)
	require.Equal(t, "new", got, "two lagging replicas that agree once are not enough")
	require.Equal(t, int32(5), atomic.LoadInt32(&calls))
}

func TestUntilAgree_readsThatKeepChangingTimeOut(t *testing.T) {
	var n int32
	o := Options{What: "x", Timeout: 20 * time.Millisecond, Interval: quick}

	_, err := UntilAgree(context.Background(), o, func(context.Context) (int32, error) {
		return atomic.AddInt32(&n, 1), nil
	}, func(a, b int32) bool { return a == b })

	var timeout *TimeoutError
	require.ErrorAs(t, err, &timeout)
}

func TestRetry_runsTheFunctionUntilItSucceeds(t *testing.T) {
	busy := errors.New("busy")
	var calls int32
	o := quickOptions("the call")
	o.Retryable = func(err error) bool { return errors.Is(err, busy) }

	err := Retry(context.Background(), o, func(context.Context) error {
		if atomic.AddInt32(&calls, 1) < 3 {
			return busy
		}
		return nil
	})

	require.NoError(t, err)
	require.Equal(t, int32(3), atomic.LoadInt32(&calls))
}

func TestRetry_withoutAClassifierEveryErrorIsFatal(t *testing.T) {
	boom := errors.New("boom")

	err := Retry(context.Background(), quickOptions("x"), func(context.Context) error { return boom })

	require.Same(t, boom, err)
}

func TestDefaults_oneIntervalAndOneBackoffForEveryCaller(t *testing.T) {
	require.Equal(t, time.Second, DefaultInterval)
	require.Equal(t, 5*time.Second, DefaultMaxInterval)
	require.Equal(t, time.Minute, DefaultTimeout)

	var got []time.Duration
	for d, i := time.Duration(0), 0; i < 6; i++ {
		d = nextInterval(d, 0, 0)
		got = append(got, d)
	}
	require.Equal(t, []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 5 * time.Second, 5 * time.Second, 5 * time.Second}, got)
}

func TestNextInterval_aFixedIntervalDoesNotBackOff(t *testing.T) {
	require.Equal(t, 3*time.Second, nextInterval(0, 3*time.Second, 0))
	require.Equal(t, 3*time.Second, nextInterval(3*time.Second, 3*time.Second, 0))
}

func TestOptions_zeroValuesTakeTheDefaults(t *testing.T) {
	var calls int32
	started := time.Now()

	err := Until(context.Background(), Options{What: "x"}, func(context.Context) (bool, error) {
		return atomic.AddInt32(&calls, 1) == 2, nil
	})

	require.NoError(t, err)
	require.GreaterOrEqual(t, time.Since(started), DefaultInterval-50*time.Millisecond, "the default pause applies between reads")
}

func TestIsTimeout(t *testing.T) {
	err := Until(context.Background(), Options{What: "x", Timeout: 10 * time.Millisecond, Interval: quick},
		func(context.Context) (bool, error) { return false, nil })

	require.True(t, IsTimeout(err))
	require.False(t, IsTimeout(errors.New("other")))
	require.False(t, IsTimeout(nil))
}

func TestDescribe_wordsATimeoutAndKeepsItTyped(t *testing.T) {
	err := Until(context.Background(), Options{What: "x", Timeout: 10 * time.Millisecond, Interval: quick},
		func(context.Context) (bool, error) { return false, nil })

	described := Describe(err, func(te *TimeoutError) string { return "my words about " + te.What })

	require.EqualError(t, described, "my words about x")
	require.True(t, IsTimeout(described))
	other := errors.New("other")
	require.Same(t, other, Describe(other, func(*TimeoutError) string { return "unused" }))
	require.NoError(t, Describe(nil, func(*TimeoutError) string { return "unused" }))
}

func TestUntil_delayHoldsBackTheFirstRead(t *testing.T) {
	started := time.Now()
	var first time.Duration
	o := quickOptions("x")
	o.Delay = 50 * time.Millisecond

	err := Until(context.Background(), o, func(context.Context) (bool, error) {
		first = time.Since(started)
		return true, nil
	})

	require.NoError(t, err)
	require.GreaterOrEqual(t, first, 50*time.Millisecond)
}

func TestUntil_aTimeoutDuringTheDelayIsATimeout(t *testing.T) {
	o := Options{What: "x", Timeout: 10 * time.Millisecond, Delay: time.Minute}

	err := Until(context.Background(), o, func(context.Context) (bool, error) { return true, nil })

	require.True(t, IsTimeout(err))
}

func TestNextInterval_aMaxIntervalMakesTheIntervalTheFirstStepOfABackoff(t *testing.T) {
	var got []time.Duration
	for d, i := time.Duration(0), 0; i < 5; i++ {
		d = nextInterval(d, time.Second, 5*time.Second)
		got = append(got, d)
	}
	require.Equal(t, []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 5 * time.Second, 5 * time.Second}, got)
}

func TestUntilAgree_aTimeoutReturnsTheLastRead(t *testing.T) {
	var n int32
	o := Options{What: "x", Timeout: 20 * time.Millisecond, Interval: quick}

	got, err := UntilAgree(context.Background(), o, func(context.Context) (int32, error) {
		return atomic.AddInt32(&n, 1), nil
	}, func(a, b int32) bool { return a == b })

	require.True(t, IsTimeout(err))
	require.Positive(t, got)
}

func TestContextEnded_toldApartFromTheWaitsOwnTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	byContext := Until(ctx, Options{What: "x", Timeout: time.Minute, Interval: quick}, func(context.Context) (bool, error) { return false, nil })
	own := Until(context.Background(), Options{What: "x", Timeout: 20 * time.Millisecond, Interval: quick}, func(ctx context.Context) (bool, error) {
		<-ctx.Done() // a read cut by the wait's own bound
		return false, ctx.Err()
	})

	require.True(t, ContextEnded(byContext))
	require.True(t, IsTimeout(own))
	require.False(t, ContextEnded(own), "the wait's own bound is not the caller's deadline")
	require.False(t, ContextEnded(nil))
}

func TestUntil_aFatalErrorThatArrivesAsTheWaitEndsIsStillReturned(t *testing.T) {
	boom := errors.New("boom")
	o := Options{What: "x", Timeout: 20 * time.Millisecond, Interval: quick}

	err := Until(context.Background(), o, func(ctx context.Context) (bool, error) {
		<-ctx.Done()
		return false, boom // the service's own answer, not the context's
	})

	require.ErrorIs(t, err, boom)
	require.False(t, IsTimeout(err))
}

func TestUntil_onceIsOneRealTryOnTheCallersContext(t *testing.T) {
	var calls int32
	var hadDeadline bool

	err := Until(context.Background(), Options{What: "x", Timeout: Once, Interval: quick}, func(ctx context.Context) (bool, error) {
		atomic.AddInt32(&calls, 1)
		_, hadDeadline = ctx.Deadline()
		return false, nil
	})

	require.True(t, IsTimeout(err))
	require.Equal(t, int32(1), atomic.LoadInt32(&calls))
	require.False(t, hadDeadline, "the one try is not cut by a deadline of its own")
	require.NoError(t, Until(context.Background(), Options{What: "x", Timeout: Once}, func(context.Context) (bool, error) { return true, nil }))
	require.Equal(t, Once, Bound(0))
	require.Equal(t, time.Second, Bound(time.Second))
}
