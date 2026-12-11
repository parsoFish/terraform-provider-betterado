// Package retry holds the provider's waits. Production code waits through
// until.go: Until, UntilValue, UntilDiff, UntilGone, UntilState, UntilAgree and
// Retry, each configured by Options (a timeout that a context deadline can only
// shorten, a backoff, how many reads in a row must settle, which errors mean "not
// yet"). They return a *TimeoutError that names what was waited for, which
// Describe, IsTimeout and ContextEnded (errors.go) turn into the message a
// resource reports. Read until.go first, then git grep for who calls what.
//
// state.go (StateChangeConf, WaitForStateContext) and retry.go (RetryContext) are
// a second, older style: they poll a refresh function in a goroutine of its own,
// so a wait never takes longer than its Timeout plus a 30 second grace period. A
// refresh still running when the timeout falls gets that period to finish; if it
// is still running after it, the wait returns a *TimeoutError and the refresh is
// abandoned (it keeps running, its result discarded), so a refresh must be safe
// to outlive the wait. Nothing under azuredevops/internal/service calls them
// now; only this package's tests and some acceptance tests do. Use the Until
// family for new waits.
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

// refreshGracePeriod is how long a refresh that is still running when the
// timeout falls may take to finish. A variable so tests can shorten it.
var refreshGracePeriod = 30 * time.Second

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

// waitEvent is what the refresh goroutine tells the waiter. A progress event
// (neither done nor failed) carries the last state and result seen; the final
// event is either done, or carries the error that ended the wait. Events are the
// only way anything travels from the goroutine to the waiter.
type waitEvent struct {
	result interface{}
	state  string
	err    error
	done   bool
}

// WaitForStateContext polls Refresh until it reports a Target state and returns
// that refresh's result.
//
// A Refresh error ends the wait with that error. A state in neither Target nor
// Pending is an UnexpectedStateError (when Pending is empty any state is
// pending). Running past Timeout is a TimeoutError; a cancelled ctx ends the
// wait with its error. With no Target, a nil result means the object is gone and
// is the success. conf is not modified, and a ctx that is already cancelled
// never calls Refresh. See the package documentation for a refresh that is
// still running at the timeout.
func (c *StateChangeConf) WaitForStateContext(ctx context.Context) (interface{}, error) {
	result, _, err := c.wait(ctx)
	return result, err
}

// wait is WaitForStateContext that also returns the result of the last refresh
// that was not final: RetryContext reads the error of its last failed attempt
// from there.
func (c *StateChangeConf) wait(ctx context.Context) (final, lastProgress interface{}, err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	conf := *c
	if conf.NotFoundChecks == 0 {
		conf.NotFoundChecks = defaultNotFoundChecks
	}
	if conf.ContinuousTargetOccurence == 0 {
		conf.ContinuousTargetOccurence = 1
	}

	events := make(chan waitEvent, 1)
	stop := make(chan struct{})    // closed to make the goroutine stop after the refresh it is in
	abandon := make(chan struct{}) // closed when the waiter has returned: nothing reads events any more
	defer close(abandon)
	go conf.poll(events, stop, abandon)

	timeout := time.NewTimer(conf.Timeout)
	defer timeout.Stop()

	var lastState string
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return nil, lastProgress, &TimeoutError{LastState: lastState, Timeout: conf.Timeout, ExpectedState: conf.Target}
			}
			if ev.done || ev.err != nil {
				return ev.result, lastProgress, ev.err
			}
			lastState, lastProgress = ev.state, ev.result
		case <-ctx.Done():
			close(stop)
			return nil, lastProgress, ctx.Err()
		case <-timeout.C:
			close(stop)
			return graceWait(ctx, conf, events, lastState, lastProgress)
		}
	}
}

// graceWait gives the refresh that was running at the timeout until
// refreshGracePeriod to finish.
func graceWait(ctx context.Context, conf StateChangeConf, events <-chan waitEvent, lastState string, lastProgress interface{}) (interface{}, interface{}, error) {
	grace := time.NewTimer(refreshGracePeriod)
	defer grace.Stop()

	var lastErr error
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return nil, lastProgress, &TimeoutError{LastError: lastErr, LastState: lastState, Timeout: conf.Timeout, ExpectedState: conf.Target}
			}
			if ev.done {
				return ev.result, lastProgress, nil
			}
			lastState = ev.state
			if ev.err != nil {
				lastErr = ev.err
			} else {
				lastProgress = ev.result
			}
		case <-ctx.Done():
			return nil, lastProgress, &TimeoutError{LastError: lastErr, LastState: lastState, Timeout: conf.Timeout, ExpectedState: conf.Target}
		case <-grace.C:
			return nil, lastProgress, &TimeoutError{LastError: lastErr, LastState: lastState, Timeout: conf.Timeout, ExpectedState: conf.Target}
		}
	}
}

// poll is the refresh goroutine. It sends a progress event after every refresh
// that does not end the wait and a final event (done, or the error) when one
// does, then closes events. It stops at the next pause once stop is closed, and
// drops what it cannot deliver once abandon is closed.
func (c *StateChangeConf) poll(events chan<- waitEvent, stop, abandon <-chan struct{}) {
	defer close(events)
	send := func(ev waitEvent) {
		select {
		case events <- ev:
		case <-abandon:
		}
	}
	// pause waits d and reports whether the goroutine should go on.
	pause := func(d time.Duration) bool {
		if d <= 0 {
			select {
			case <-stop:
				return false
			default:
				return true
			}
		}
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-stop:
			return false
		case <-t.C:
			return true
		}
	}

	if !pause(c.Delay) {
		return
	}

	var wait time.Duration // the first refresh follows at once
	notFound := 0
	targetOccurence := 0
	for {
		if !pause(wait) {
			return
		}
		if wait == 0 {
			wait = firstWait
		}

		res, state, err := c.Refresh()
		if err != nil {
			send(waitEvent{result: res, state: state, err: err})
			return
		}

		// Waiting for the absence of a thing.
		if res == nil && len(c.Target) == 0 {
			targetOccurence++
			if c.ContinuousTargetOccurence == targetOccurence {
				send(waitEvent{result: res, state: state, done: true})
				return
			}
			send(waitEvent{result: res, state: state})
			continue
		}

		if res == nil {
			notFound++
			if notFound > c.NotFoundChecks {
				send(waitEvent{result: res, state: state, err: &NotFoundError{Retries: notFound}})
				return
			}
		} else {
			notFound = 0
			found := false

			for _, allowed := range c.Target {
				if state == allowed {
					found = true
					targetOccurence++
					if c.ContinuousTargetOccurence == targetOccurence {
						send(waitEvent{result: res, state: state, done: true})
						return
					}
				}
			}

			for _, allowed := range c.Pending {
				if state == allowed {
					found = true
					targetOccurence = 0
					break
				}
			}

			if !found && len(c.Pending) > 0 {
				send(waitEvent{result: res, state: state, err: &UnexpectedStateError{State: state, ExpectedState: c.Target}})
				return
			}
		}

		send(waitEvent{result: res, state: state})
		wait = nextWait(wait, c.MinTimeout, c.PollInterval, targetOccurence == 0)
	}
}
