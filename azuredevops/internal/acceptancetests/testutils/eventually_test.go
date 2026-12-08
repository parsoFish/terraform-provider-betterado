package testutils

import (
	"errors"
	"testing"
	"time"
)

func TestEventuallyGone_succeedsOnceTheObjectIsGone(t *testing.T) {
	calls := 0
	err := eventuallyGone(50*time.Millisecond, time.Millisecond, func() error {
		calls++
		if calls < 3 {
			return errors.New("still exists")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("expected success once the check passes, got %v", err)
	}
	if calls != 3 {
		t.Fatalf("expected 3 calls, got %d", calls)
	}
}

func TestEventuallyGone_returnsTheLastErrorAfterTheDeadline(t *testing.T) {
	calls := 0
	err := eventuallyGone(10*time.Millisecond, time.Millisecond, func() error {
		calls++
		return errors.New("still exists")
	})
	if err == nil || err.Error() != "still exists" {
		t.Fatalf("expected the check's last error, got %v", err)
	}
	if calls < 2 {
		t.Fatalf("expected the check to be retried, got %d call(s)", calls)
	}
}

func TestEventuallyGone_checksAtLeastOnce(t *testing.T) {
	calls := 0
	if err := eventuallyGone(0, time.Millisecond, func() error { calls++; return nil }); err != nil || calls != 1 {
		t.Fatalf("expected exactly one successful call, got err=%v calls=%d", err, calls)
	}
}

func TestEventually_waitsForAWriteTheServiceHasNotYetServed(t *testing.T) {
	calls := 0
	err := eventuallyGone(50*time.Millisecond, time.Millisecond, func() error {
		calls++
		if calls < 3 {
			return errors.New("not served yet")
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Fatalf("expected success on the third look, got %v after %d call(s)", err, calls)
	}
}
