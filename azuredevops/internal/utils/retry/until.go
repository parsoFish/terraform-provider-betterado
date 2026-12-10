package retry

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

const (
	// DefaultTimeout is how long a wait lasts when Options.Timeout is not set.
	DefaultTimeout = time.Minute
	// DefaultInterval is the first pause between reads when Options.Interval is not set.
	DefaultInterval = time.Second
	// DefaultMaxInterval is the longest pause the default backoff reaches. The pause
	// doubles after every read that did not settle and is held while a streak builds.
	DefaultMaxInterval = 5 * time.Second
)

// Options bounds one wait. The zero value is a sensible wait: one minute, with
// the default backoff, every error fatal, one satisfied read to settle.
type Options struct {
	// What names what is waited for ("the board columns to show the write"). It is the
	// text of the timeout error, so say it as a noun phrase that follows "waiting for".
	What string
	// Timeout bounds the whole wait; 0 means DefaultTimeout, and Once (see Bound) means one
	// real try with no wait at all. A deadline on the context
	// (a resource's configured timeout) shortens it, never lengthens it.
	Timeout time.Duration
	// Delay is how long to wait before the first read, for an operation that cannot
	// have finished sooner (a project create). It counts against Timeout.
	Delay time.Duration
	// Interval is a fixed pause between reads; 0 means the default backoff
	// (DefaultInterval doubling to DefaultMaxInterval). Set it only where a resource has
	// a reason to be slower or quicker, and say why beside the call.
	Interval time.Duration
	// MaxInterval, when above Interval, turns Interval into the first pause of a
	// backoff that doubles up to MaxInterval (for a slow operation: a project create).
	MaxInterval time.Duration
	// Stable is how many reads in a row must settle; 0 means 1. Replicas of the
	// service catch up one at a time, so a single good read can be followed by a stale one.
	Stable int
	// Retryable says which errors from a read mean "not yet" (the poll goes on and
	// the last one is kept for the timeout error). Every other error is fatal and is
	// returned as it is. nil means every error is fatal.
	Retryable func(error) bool
}

// StateSet is the target of UntilState.
type StateSet struct {
	// Target is the states that end the wait.
	Target []string
	// Pending is the states that keep it going. When empty every state outside Target
	// is pending; otherwise a state in neither list is an *UnexpectedStateError.
	Pending []string
}

// nextInterval is the pause after one that lasted last (0 before the first
// pause). A fixed interval is returned as it is; the default backoff doubles up
// to DefaultMaxInterval.
func nextInterval(last, fixed, ceiling time.Duration) time.Duration {
	top := DefaultMaxInterval
	if ceiling > fixed {
		top = ceiling
	} else if fixed > 0 {
		return fixed
	}
	if last <= 0 {
		if fixed > 0 {
			return fixed
		}
		return DefaultInterval
	}
	return min(last*2, top)
}

// verdict is what one read says about the wait.
type verdict struct {
	done bool
	// detail says what is still different, for the timeout error.
	detail string
}

// poll is the one loop. read reports one read; a fatal error ends the wait, a
// retryable one is kept for the timeout error.
func poll(ctx context.Context, o Options, read func(context.Context) (verdict, error)) error {
	start := time.Now()
	timeout := o.Timeout
	once := timeout < 0
	if timeout == 0 {
		timeout = DefaultTimeout
	}
	wctx, cancel := ctx, context.CancelFunc(func() {})
	if !once {
		wctx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()
	if once {
		timeout = 0
	}

	need := max(o.Stable, 1)
	streak := 0
	var lastDetail string
	var lastErr error
	var pause time.Duration
	if o.Delay > 0 {
		timer := time.NewTimer(o.Delay)
		select {
		case <-wctx.Done():
			timer.Stop()
			return waitEnded(ctx, o, timeout, time.Since(start), "", nil)
		case <-timer.C:
		}
	}
	for {
		v, err := read(wctx)
		switch {
		case err == nil && v.done:
			streak++
			if streak >= need {
				return nil
			}
		case err == nil:
			streak = 0
			lastDetail = v.detail
		case wctx.Err() != nil && (isContextError(err) || o.Retryable != nil && o.Retryable(err)):
			// The wait ran out while the read was in flight, or the read was cut by it. A
			// fatal error that is the read's own, and not the context's, is returned below
			// whatever the clock says: the service answered before the wait ended.
			if !isContextError(err) {
				lastErr = err // what the cut read said is the last word
			}
			return waitEnded(ctx, o, timeout, time.Since(start), lastDetail, lastErr)
		case o.Retryable != nil && o.Retryable(err):
			streak = 0
			lastErr = err
		default:
			return err
		}

		if once && streak == 0 {
			return waitEnded(ctx, o, timeout, time.Since(start), lastDetail, lastErr) // the one try did not settle
		}
		switch {
		case streak == 0:
			pause = nextInterval(pause, o.Interval, o.MaxInterval)
		case o.Interval <= 0:
			pause = DefaultInterval // a streak is being built: read again soon
		case o.MaxInterval > o.Interval:
			pause = nextInterval(0, o.Interval, 0)
		default:
			pause = o.Interval
		}
		timer := time.NewTimer(pause)
		select {
		case <-wctx.Done():
			timer.Stop()
			return waitEnded(ctx, o, timeout, time.Since(start), lastDetail, lastErr)
		case <-timer.C:
		}
	}
}

// isContextError reports whether err is the context ending (its deadline or its cancellation),
// as opposed to a read that failed for its own reason.
func isContextError(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}

// waitEnded is the error of a wait whose context ended: a TimeoutError when a
// deadline fell (the wait's own or the resource's), the context's error naming
// what was awaited when it was cancelled.
func waitEnded(ctx context.Context, o Options, timeout, elapsed time.Duration, detail string, lastErr error) error {
	ctxErr := ctx.Err()
	if ctxErr == nil {
		return &TimeoutError{What: o.What, Timeout: timeout, LastState: detail, LastError: lastErr}
	}
	stopped := fmt.Sprintf("stopped while waiting for %s: %v", o.What, ctxErr)
	cause := ctxErr
	if lastErr != nil {
		stopped += ": " + lastErr.Error()
		cause = errors.Join(ctxErr, lastErr)
	}
	if !errors.Is(ctxErr, context.DeadlineExceeded) {
		return fmt.Errorf("stopped while waiting for %s: %w", o.What, cause)
	}
	// The resource's own deadline fell before the wait's: still a timeout, and
	// errors.Is(err, context.DeadlineExceeded) holds.
	// Timeout is the bound that applied: the caller's own deadline, which is how long the wait ran.
	return &TimeoutError{What: o.What, Timeout: elapsed.Round(time.Second), LastState: detail, LastError: cause, Message: stopped, ByContext: true}
}

// Until polls check until it reports done (Options.Stable times in a row).
func Until(ctx context.Context, o Options, check func(context.Context) (bool, error)) error {
	return poll(ctx, o, func(ctx context.Context) (verdict, error) {
		done, err := check(ctx)
		return verdict{done: done}, err
	})
}

// UntilDiff polls check until it reports no difference. check returns what is still
// different (empty once the read shows the write); the last difference is named in
// the timeout error.
func UntilDiff(ctx context.Context, o Options, check func(context.Context) (string, error)) error {
	return poll(ctx, o, func(ctx context.Context) (verdict, error) {
		difference, err := check(ctx)
		return verdict{done: difference == "", detail: difference}, err
	})
}

// UntilValue polls check until it reports done and returns the value of the read that
// settled the wait. After a timeout it returns the last value a read produced without
// an error (the zero value when none did), so a caller can show what the service
// answered; after a fatal error it returns the zero value.
func UntilValue[T any](ctx context.Context, o Options, check func(context.Context) (T, bool, error)) (T, error) {
	var last T
	var fatal bool
	err := poll(ctx, o, func(ctx context.Context) (verdict, error) {
		value, done, err := check(ctx)
		if err != nil {
			fatal = true
			return verdict{}, err
		}
		fatal = false
		last = value
		return verdict{done: done}, nil
	})
	if err != nil && fatal && !IsTimeout(err) {
		var zero T
		return zero, err
	}
	return last, err
}

// UntilGone polls probe until it reports that the object is no longer served
// (present false). A 404 is the caller's to turn into (false, nil).
func UntilGone(ctx context.Context, o Options, probe func(context.Context) (present bool, err error)) error {
	return Until(ctx, o, func(ctx context.Context) (bool, error) {
		present, err := probe(ctx)
		return !present, err
	})
}

// UntilState polls read until it reports a state in states.Target.
func UntilState(ctx context.Context, o Options, states StateSet, read func(context.Context) (string, error)) error {
	var state string
	err := poll(ctx, o, func(ctx context.Context) (verdict, error) {
		s, err := read(ctx)
		if err != nil {
			return verdict{}, err
		}
		state = s
		if slices.Contains(states.Target, s) {
			return verdict{done: true, detail: s}, nil
		}
		if len(states.Pending) > 0 && !slices.Contains(states.Pending, s) {
			return verdict{}, &UnexpectedStateError{State: s, ExpectedState: states.Target}
		}
		return verdict{detail: s}, nil
	})
	var timeout *TimeoutError
	if errors.As(err, &timeout) {
		timeout.ExpectedState = states.Target
		timeout.LastState = state
	}
	return err
}

// UntilAgree polls read until two reads in a row agree (equal reports true) and
// returns the last. Options.Stable asks for that many agreeing pairs in a row. After a timeout it returns the last read with the
// *TimeoutError, so a caller that accepts a still-changing value can use it; after
// a fatal error it returns the zero value.
func UntilAgree[T any](ctx context.Context, o Options, read func(context.Context) (T, error), equal func(a, b T) bool) (T, error) {
	var last T
	have, fatal := false, false
	err := poll(ctx, Options{What: o.What, Timeout: o.Timeout, Delay: o.Delay, Interval: o.Interval, MaxInterval: o.MaxInterval, Stable: o.Stable, Retryable: o.Retryable},
		func(ctx context.Context) (verdict, error) {
			got, err := read(ctx)
			if err != nil {
				have, fatal = false, true
				return verdict{}, err
			}
			fatal = false
			agreed := have && equal(last, got)
			last, have = got, true
			if agreed {
				return verdict{done: true}, nil
			}
			return verdict{detail: "the reads still differ"}, nil
		})
	if err != nil && fatal && !IsTimeout(err) {
		var zero T
		return zero, err
	}
	return last, err
}

// Retry calls f until it returns nil. Errors o.Retryable accepts are retried until
// the timeout, whose error carries the last of them; any other error is returned
// at once.
func Retry(ctx context.Context, o Options, f func(context.Context) error) error {
	return Until(ctx, o, func(ctx context.Context) (bool, error) {
		if err := f(ctx); err != nil {
			return false, err
		}
		return true, nil
	})
}

// Or returns d, or def when d is zero: a resource's own bound (a test shortens it) wins over
// the named default the call site passes, so converting a wait to this package never shortens it.
func Or(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// Once, as Options.Timeout, is a single real try: the read runs on the caller's own context,
// with no deadline of its own, and a read that does not settle ends the wait at once.
const Once time.Duration = -1

// Bound is d as an Options.Timeout where a configured wait of zero means "do not wait": d when
// it is positive, otherwise Once. (Zero itself would mean DefaultTimeout.)
func Bound(d time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return Once
}
