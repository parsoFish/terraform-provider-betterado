package testutils

import (
	"fmt"
	"testing"
)

// heldBackSkipMessage is the reason SkipHeldBack gives for skipping a test.
func heldBackSkipMessage(typeName string) string {
	return fmt.Sprintf("%s: held back from 3.0.0: not served by the provider", typeName)
}

// SkipHeldBack skips the calling acceptance test of a type the provider does
// not serve in 3.0.0 (it has never run against a live organisation). Call it
// as the first line of the test. To re-admit the type, move it back into the
// provider's served list and remove the call.
func SkipHeldBack(t testing.TB, typeName string) {
	t.Helper()
	t.Skip(heldBackSkipMessage(typeName))
}
