// Package retry is the repository's one wait helper: poll a refresh function
// until an object reaches a target state (StateChangeConf), or retry a function
// until it stops failing (RetryContext). It is standard library only and keeps
// the polling semantics resources were written against: the first refresh runs
// at once (after Delay), later ones back off from MinTimeout to ten seconds, and
// a refresh that is running when the timeout falls is allowed to finish.
package retry

import (
	"context"
	"time"
)

const (
	// defaultNotFoundChecks is how many consecutive nil results a wait tolerates.
	defaultNotFoundChecks = 20
	// firstWait is the pause before the second refresh, before it is raised to MinTimeout.
	firstWait = 100 * time.Millisecond
	// maxWait caps the exponential backoff between refreshes.
	maxWait = 10 * time.Second
	// maxPollInterval is the longest PollInterval that is honoured.
	maxPollInterval = 180 * time.Second
)

// StateRefreshFunc refreshes the watched object. result is returned to the
// caller when the target state is reached; a nil result means "not found".
// state is the object's current state; err ends the wait at once.
type StateRefreshFunc func() (result interface{}, state string, err error)

// StateChangeConf configures WaitForStateContext.
type StateChangeConf struct {
	Delay          time.Duration    // Wait this long before the first refresh
	Pending        []string         // States that are allowed and keep the wait going
	Refresh        StateRefreshFunc // Refreshes the current state
	Target         []string         // States that end the wait
	Timeout        time.Duration    // How long to wait in all, Delay included
	MinTimeout     time.Duration    // Smallest pause between refreshes
	PollInterval   time.Duration    // When set, the pause between refreshes instead of the backoff
	NotFoundChecks int              // Consecutive nil results tolerated; 0 means 20

	// ContinuousTargetOccurence is how many refreshes in a row must report a
	// Target state; 0 means 1. It works around APIs that flap.
	ContinuousTargetOccurence int
}

// nextWait is the pause before the next refresh. While the target has not been
// seen (backoff true) the previous pause doubles; a PollInterval below three
// minutes replaces it; otherwise it is held between minTimeout and ten seconds.
func nextWait(wait, minTimeout, pollInterval time.Duration, backoff bool) time.Duration {
	if backoff {
		wait *= 2
	}
	if pollInterval > 0 && pollInterval < maxPollInterval {
		return pollInterval
	}
	if wait < minTimeout {
		return minTimeout
	}
	if wait > maxWait {
		return maxWait
	}
	return wait
}

// WaitForStateContext polls Refresh until it reports a Target state and returns
// that refresh's result.
//
// A Refresh error ends the wait with that error. A state in neither Target nor
// Pending is an UnexpectedStateError (when Pending is empty any state is
// pending). Running past Timeout is a TimeoutError; a cancelled ctx ends the
// wait with its error. With no Target, a nil result means the object is gone and
// is the success. conf is not modified.
func (c *StateChangeConf) WaitForStateContext(ctx context.Context) (interface{}, error) {
	conf := *c
	if conf.NotFoundChecks == 0 {
		conf.NotFoundChecks = defaultNotFoundChecks
	}
	if conf.ContinuousTargetOccurence == 0 {
		conf.ContinuousTargetOccurence = 1
	}

	timeout := time.NewTimer(conf.Timeout)
	defer timeout.Stop()

	var lastState string
	timedOut := func() error {
		return &TimeoutError{LastState: lastState, Timeout: conf.Timeout, ExpectedState: conf.Target}
	}
	// pause waits d (not at all for d <= 0) and reports why the wait must end, if it must.
	pause := func(d time.Duration) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		select {
		case <-timeout.C:
			return timedOut()
		default:
		}
		if d <= 0 {
			return nil
		}
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timeout.C:
			return timedOut()
		case <-t.C:
			return nil
		}
	}

	if err := pause(conf.Delay); err != nil {
		return nil, err
	}

	var wait time.Duration // the first refresh follows at once
	notFound := 0
	targetOccurence := 0
	for {
		if err := pause(wait); err != nil {
			return nil, err
		}
		if wait == 0 {
			wait = firstWait
		}

		res, state, err := conf.Refresh()
		lastState = state
		if err != nil {
			return res, err
		}

		// Waiting for the absence of a thing.
		if res == nil && len(conf.Target) == 0 {
			targetOccurence++
			if conf.ContinuousTargetOccurence == targetOccurence {
				return res, nil
			}
			continue
		}

		if res == nil {
			notFound++
			if notFound > conf.NotFoundChecks {
				return res, &NotFoundError{Retries: notFound}
			}
		} else {
			notFound = 0
			found := false

			for _, allowed := range conf.Target {
				if state == allowed {
					found = true
					targetOccurence++
					if conf.ContinuousTargetOccurence == targetOccurence {
						return res, nil
					}
				}
			}

			for _, allowed := range conf.Pending {
				if state == allowed {
					found = true
					targetOccurence = 0
					break
				}
			}

			if !found && len(conf.Pending) > 0 {
				return res, &UnexpectedStateError{State: state, ExpectedState: conf.Target}
			}
		}

		wait = nextWait(wait, conf.MinTimeout, conf.PollInterval, targetOccurence == 0)
	}
}
