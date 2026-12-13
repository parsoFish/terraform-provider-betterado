package testutils

import "testing"

func TestRunTagNamePrefix(t *testing.T) {
	t.Setenv(RunTagEnvVar, "c17h")
	prefix, ok := RunTagNamePrefix()
	if !ok || prefix != "test-acc-c17h-" {
		t.Fatalf("RunTagNamePrefix() = %q, %v", prefix, ok)
	}

	t.Setenv(RunTagEnvVar, "")
	if prefix, ok := RunTagNamePrefix(); ok || prefix != "" {
		t.Fatalf("with no tag nothing can be told from another run's fixtures: got %q, %v", prefix, ok)
	}

	t.Setenv(RunTagEnvVar, "Bad Tag")
	if _, ok := RunTagNamePrefix(); ok {
		t.Fatal("a tag that is not 1-8 lowercase alphanumerics identifies nothing")
	}
}
