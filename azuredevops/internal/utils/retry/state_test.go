package retry

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// fast keeps every poll in these tests at about a millisecond.
const fast = time.Millisecond

func TestWaitForStateContext_returnsTheResultOfTheFirstRefreshInTheTargetState(t *testing.T) {
	var calls int32
	conf := &StateChangeConf{
		Pending:    []string{"Waiting"},
		Target:     []string{"Done"},
		Timeout:    5 * time.Second,
		MinTimeout: fast,
		Refresh: func() (interface{}, string, error) {
			if atomic.AddInt32(&calls, 1) < 3 {
				return "partial", "Waiting", nil
			}
			return "final", "Done", nil
		},
	}

	got, err := conf.WaitForStateContext(context.Background())

	require.NoError(t, err)
	require.Equal(t, "final", got)
	require.Equal(t, int32(3), atomic.LoadInt32(&calls))
}

func TestWaitForStateContext_returnsTheRefreshErrorAtOnce(t *testing.T) {
	boom := errors.New("boom")
	var calls int32
	conf := &StateChangeConf{
		Pending:    []string{"Waiting"},
		Target:     []string{"Done"},
		Timeout:    5 * time.Second,
		MinTimeout: fast,
		Refresh: func() (interface{}, string, error) {
			atomic.AddInt32(&calls, 1)
			return nil, "", boom
		},
	}

	_, err := conf.WaitForStateContext(context.Background())

	require.ErrorIs(t, err, boom)
	require.Equal(t, int32(1), atomic.LoadInt32(&calls))
}

func TestWaitForStateContext_aStateOutsideTargetAndPendingIsAnError(t *testing.T) {
	conf := &StateChangeConf{
		Pending:    []string{"Waiting"},
		Target:     []string{"Done"},
		Timeout:    5 * time.Second,
		MinTimeout: fast,
		Refresh: func() (interface{}, string, error) {
			return "x", "Exploded", nil
		},
	}

	_, err := conf.WaitForStateContext(context.Background())

	var unexpected *UnexpectedStateError
	require.ErrorAs(t, err, &unexpected)
	require.Equal(t, "Exploded", unexpected.State)
	require.Equal(t, []string{"Done"}, unexpected.ExpectedState)
	require.Contains(t, err.Error(), "unexpected state 'Exploded', wanted target 'Done'")
}

func TestWaitForStateContext_anyStateIsPendingWhenNoneIsListed(t *testing.T) {
	var calls int32
	conf := &StateChangeConf{
		Target:     []string{"Done"},
		Timeout:    5 * time.Second,
		MinTimeout: fast,
		Refresh: func() (interface{}, string, error) {
			if atomic.AddInt32(&calls, 1) < 2 {
				return "x", "Anything", nil
			}
			return "x", "Done", nil
		},
	}

	_, err := conf.WaitForStateContext(context.Background())

	require.NoError(t, err)
	require.Equal(t, int32(2), atomic.LoadInt32(&calls))
}

func TestWaitForStateContext_timesOutWithTheLastState(t *testing.T) {
	conf := &StateChangeConf{
		Pending:    []string{"Waiting"},
		Target:     []string{"Done"},
		Timeout:    60 * time.Millisecond,
		MinTimeout: fast,
		Refresh: func() (interface{}, string, error) {
			return "x", "Waiting", nil
		},
	}

	_, err := conf.WaitForStateContext(context.Background())

	var timeout *TimeoutError
	require.ErrorAs(t, err, &timeout)
	require.Equal(t, "Waiting", timeout.LastState)
	require.Equal(t, 60*time.Millisecond, timeout.Timeout)
	require.Equal(t, "timeout while waiting for state to become 'Done' (last state: 'Waiting', timeout: 60ms)", err.Error())
}

func TestWaitForStateContext_aCancelledContextEndsTheWaitWithItsError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	conf := &StateChangeConf{
		Pending:    []string{"Waiting"},
		Target:     []string{"Done"},
		Timeout:    time.Minute,
		MinTimeout: fast,
		Refresh: func() (interface{}, string, error) {
			cancel()
			return "x", "Waiting", nil
		},
	}

	_, err := conf.WaitForStateContext(ctx)

	require.ErrorIs(t, err, context.Canceled)
}

func TestWaitForStateContext_delayHoldsBackTheFirstRefresh(t *testing.T) {
	started := time.Now()
	var firstRefreshAfter time.Duration
	conf := &StateChangeConf{
		Pending:    []string{"Waiting"},
		Target:     []string{"Done"},
		Timeout:    5 * time.Second,
		Delay:      80 * time.Millisecond,
		MinTimeout: fast,
		Refresh: func() (interface{}, string, error) {
			firstRefreshAfter = time.Since(started)
			return "x", "Done", nil
		},
	}

	_, err := conf.WaitForStateContext(context.Background())

	require.NoError(t, err)
	require.GreaterOrEqual(t, firstRefreshAfter, 80*time.Millisecond)
}

func TestWaitForStateContext_aTimeoutDuringTheDelayIsATimeout(t *testing.T) {
	var calls int32
	conf := &StateChangeConf{
		Target:  []string{"Done"},
		Timeout: 20 * time.Millisecond,
		Delay:   time.Minute,
		Refresh: func() (interface{}, string, error) {
			atomic.AddInt32(&calls, 1)
			return "x", "Done", nil
		},
	}

	_, err := conf.WaitForStateContext(context.Background())

	var timeout *TimeoutError
	require.ErrorAs(t, err, &timeout)
	require.Zero(t, atomic.LoadInt32(&calls))
}

func TestWaitForStateContext_continuousTargetOccurenceNeedsConsecutiveHits(t *testing.T) {
	var calls int32
	conf := &StateChangeConf{
		Pending:                   []string{"Waiting"},
		Target:                    []string{"Done"},
		ContinuousTargetOccurence: 3,
		Timeout:                   5 * time.Second,
		PollInterval:              fast,
		Refresh: func() (interface{}, string, error) {
			// Two hits, a Waiting that resets the run, then three hits.
			switch atomic.AddInt32(&calls, 1) {
			case 1, 2, 4, 5, 6:
				return "x", "Done", nil
			default:
				return "x", "Waiting", nil
			}
		},
	}

	_, err := conf.WaitForStateContext(context.Background())

	require.NoError(t, err)
	require.Equal(t, int32(6), atomic.LoadInt32(&calls))
}

func TestWaitForStateContext_aNilResultWithNoTargetMeansTheObjectIsGone(t *testing.T) {
	var calls int32
	conf := &StateChangeConf{
		Pending:    []string{"deleting"},
		Timeout:    5 * time.Second,
		MinTimeout: fast,
		Refresh: func() (interface{}, string, error) {
			if atomic.AddInt32(&calls, 1) < 3 {
				return "still", "deleting", nil
			}
			return nil, "", nil
		},
	}

	got, err := conf.WaitForStateContext(context.Background())

	require.NoError(t, err)
	require.Nil(t, got)
	require.Equal(t, int32(3), atomic.LoadInt32(&calls))
}

func TestWaitForStateContext_aNilResultWithATargetIsNotFoundOnceTheChecksRunOut(t *testing.T) {
	var calls int32
	conf := &StateChangeConf{
		Pending:        []string{"Waiting"},
		Target:         []string{"Done"},
		NotFoundChecks: 2,
		Timeout:        5 * time.Second,
		MinTimeout:     fast,
		Refresh: func() (interface{}, string, error) {
			atomic.AddInt32(&calls, 1)
			return nil, "", nil
		},
	}

	_, err := conf.WaitForStateContext(context.Background())

	var notFound *NotFoundError
	require.ErrorAs(t, err, &notFound)
	require.Equal(t, 3, notFound.Retries)
	require.Equal(t, int32(3), atomic.LoadInt32(&calls))
	require.Equal(t, "couldn't find resource (3 retries)", err.Error())
}

func TestWaitForStateContext_doesNotChangeTheConfigItIsGiven(t *testing.T) {
	conf := &StateChangeConf{
		Target:     []string{"Done"},
		Timeout:    time.Second,
		MinTimeout: fast,
		Refresh:    func() (interface{}, string, error) { return "x", "Done", nil },
	}
	before := *conf

	_, err := conf.WaitForStateContext(context.Background())

	require.NoError(t, err)
	require.Zero(t, conf.NotFoundChecks)
	require.Zero(t, conf.ContinuousTargetOccurence)
	require.Equal(t, before.Target, conf.Target)
}

func TestNextWait(t *testing.T) {
	tests := []struct {
		name       string
		wait       time.Duration
		minTimeout time.Duration
		poll       time.Duration
		backoff    bool
		want       time.Duration
	}{
		{"first poll doubles up to the minimum", 100 * time.Millisecond, 500 * time.Millisecond, 0, true, 500 * time.Millisecond},
		{"doubles while above the minimum", 500 * time.Millisecond, 500 * time.Millisecond, 0, true, time.Second},
		{"is capped at ten seconds", 8 * time.Second, 500 * time.Millisecond, 0, true, 10 * time.Second},
		{"stays capped", 10 * time.Second, 500 * time.Millisecond, 0, true, 10 * time.Second},
		{"a poll interval replaces the backoff", 4 * time.Second, 500 * time.Millisecond, 3 * time.Second, true, 3 * time.Second},
		{"a poll interval of three minutes or more is ignored", 100 * time.Millisecond, 500 * time.Millisecond, 180 * time.Second, true, 500 * time.Millisecond},
		{"no doubling while the target is being confirmed", 2 * time.Second, 500 * time.Millisecond, 0, false, 2 * time.Second},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, nextWait(tc.wait, tc.minTimeout, tc.poll, tc.backoff))
		})
	}
}

func TestTimeoutError_messages(t *testing.T) {
	require.Equal(t, "timeout while waiting for resource to be gone",
		(&TimeoutError{}).Error())
	require.Equal(t, "timeout while waiting for state to become 'a, b' (timeout: 1s): bad",
		(&TimeoutError{LastError: errors.New("bad"), Timeout: time.Second, ExpectedState: []string{"a", "b"}}).Error())
	require.True(t, strings.HasPrefix((&NotFoundError{}).Error(), "couldn't find resource"))
	require.Equal(t, "custom", (&NotFoundError{Message: "custom"}).Error())
}
