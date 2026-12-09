package retry

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// NotFoundError is returned when Refresh keeps reporting no object (a nil
// result) for more consecutive checks than the config allows.
type NotFoundError struct {
	LastError error
	Message   string
	Retries   int
}

func (e *NotFoundError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Retries > 0 {
		return fmt.Sprintf("couldn't find resource (%d retries)", e.Retries)
	}
	return "couldn't find resource"
}

func (e *NotFoundError) Unwrap() error { return e.LastError }

// UnexpectedStateError is returned when Refresh reports a state that is neither
// in Target nor in Pending.
type UnexpectedStateError struct {
	LastError     error
	State         string
	ExpectedState []string
}

func (e *UnexpectedStateError) Error() string {
	return fmt.Sprintf(
		"unexpected state '%s', wanted target '%s'. last error: %s",
		e.State,
		strings.Join(e.ExpectedState, ", "),
		e.LastError,
	)
}

func (e *UnexpectedStateError) Unwrap() error { return e.LastError }

// TimeoutError is returned when the wait runs out of time before the target
// state is reached.
type TimeoutError struct {
	LastError     error
	LastState     string
	Timeout       time.Duration
	ExpectedState []string
	// What names what was waited for ("the board columns to show the write"). The
	// Until family always sets it.
	What string
	// ByContext is true when the caller's own context deadline (a resource's
	// configured timeout) ended the wait, not the bound of the wait itself.
	ByContext bool
	// Message, when set, is the whole text of the error: the caller's own wording of
	// the timeout (see Describe), the error staying a *TimeoutError.
	Message string
}

func (e *TimeoutError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.What != "" {
		return e.whatMessage()
	}
	expectedState := "resource to be gone"
	if len(e.ExpectedState) > 0 {
		expectedState = fmt.Sprintf("state to become '%s'", strings.Join(e.ExpectedState, ", "))
	}

	var extraInfo []string
	if e.LastState != "" {
		extraInfo = append(extraInfo, fmt.Sprintf("last state: '%s'", e.LastState))
	}
	if e.Timeout > 0 {
		extraInfo = append(extraInfo, fmt.Sprintf("timeout: %s", e.Timeout.String()))
	}

	suffix := ""
	if len(extraInfo) > 0 {
		suffix = fmt.Sprintf(" (%s)", strings.Join(extraInfo, ", "))
	}

	if e.LastError != nil {
		return fmt.Sprintf("timeout while waiting for %s%s: %s", expectedState, suffix, e.LastError)
	}
	return fmt.Sprintf("timeout while waiting for %s%s", expectedState, suffix)
}

func (e *TimeoutError) Unwrap() error { return e.LastError }

// whatMessage is the message of a timeout that names what it waited for.
func (e *TimeoutError) whatMessage() string {
	msg := fmt.Sprintf("timed out after %s waiting for %s", e.Timeout, e.What)
	if e.LastState != "" {
		msg += fmt.Sprintf(" (last: %s)", e.LastState)
	}
	if e.LastError != nil {
		msg += ": " + e.LastError.Error()
	}
	return msg
}

// IsTimeout reports whether err is, or wraps, a TimeoutError.
func IsTimeout(err error) bool {
	var timeout *TimeoutError
	return errors.As(err, &timeout)
}

// Describe words a timeout in the caller's terms. When err is, or wraps, a
// TimeoutError the result is a copy of it whose text is words(it), still a
// *TimeoutError for errors.As; any other error, and a wait ended by the context's own
// deadline, is returned as it is.
func Describe(err error, words func(*TimeoutError) string) error {
	var timeout *TimeoutError
	if !errors.As(err, &timeout) {
		return err
	}
	if timeout.Message != "" {
		return err // the resource's own deadline ended the wait: the context's words stand
	}
	described := *timeout
	described.Message = words(timeout)
	return &described
}

// ContextEnded reports whether err is a timeout that the caller's own context
// deadline caused (the resource's configured timeout), as opposed to the wait's
// own bound.
func ContextEnded(err error) bool {
	var timeout *TimeoutError
	return errors.As(err, &timeout) && timeout.ByContext
}
