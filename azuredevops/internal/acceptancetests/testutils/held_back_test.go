package testutils

import (
	"strings"
	"testing"
)

func TestSkipHeldBack_skipsBeforeTheBodyRuns(t *testing.T) {
	reached := false
	t.Run("held back", func(t *testing.T) {
		SkipHeldBack(t, "betterado_audit_stream")
		reached = true
	})
	if reached {
		t.Fatal("SkipHeldBack must stop the test before its body runs")
	}
}

func TestHeldBackSkipMessage_namesTheTypeAndTheRelease(t *testing.T) {
	msg := heldBackSkipMessage("betterado_audit_stream")
	for _, want := range []string{"betterado_audit_stream", "held back from 3.0.0: not served by the provider"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("message %q does not contain %q", msg, want)
		}
	}
}
