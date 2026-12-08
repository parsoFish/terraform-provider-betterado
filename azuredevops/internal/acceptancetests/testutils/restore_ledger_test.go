package testutils

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type restoreLedgerTestPayload struct {
	Policy string `json:"policy"`
	Value  bool   `json:"value"`
}

func TestRestoreLedger_RecordPendingClear(t *testing.T) {
	t.Setenv(LedgerDirEnvVar, t.TempDir())
	ledger, err := NewRestoreLedger("organization-policy-Policy.AllowRequestAccessToken")
	if err != nil {
		t.Fatalf("NewRestoreLedger: %v", err)
	}

	var got restoreLedgerTestPayload
	pending, err := ledger.Pending(&got)
	if err != nil || pending {
		t.Fatalf("a fresh ledger has nothing pending, got pending=%v err=%v", pending, err)
	}

	if err := ledger.Record(restoreLedgerTestPayload{Policy: "Policy.AllowRequestAccessToken", Value: true}); err != nil {
		t.Fatalf("Record: %v", err)
	}
	pending, err = ledger.Pending(&got)
	if err != nil || !pending {
		t.Fatalf("a recorded ledger is pending, got pending=%v err=%v", pending, err)
	}
	if got.Policy != "Policy.AllowRequestAccessToken" || !got.Value {
		t.Fatalf("pending payload = %+v", got)
	}

	// A second ledger object with the same name sees the record: that is how a
	// re-run finds what a dead run left.
	again, err := NewRestoreLedger("organization-policy-Policy.AllowRequestAccessToken")
	if err != nil {
		t.Fatalf("NewRestoreLedger: %v", err)
	}
	var seen restoreLedgerTestPayload
	if pending, err := again.Pending(&seen); err != nil || !pending || seen != got {
		t.Fatalf("a re-run must see the record: pending=%v err=%v seen=%+v", pending, err, seen)
	}

	if err := ledger.Clear(); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if pending, err := ledger.Pending(&got); err != nil || pending {
		t.Fatalf("a cleared ledger has nothing pending, got pending=%v err=%v", pending, err)
	}
	if err := ledger.Clear(); err != nil {
		t.Fatalf("clearing twice is not an error: %v", err)
	}
}

func TestRestoreLedger_RecordReplacesAndLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(LedgerDirEnvVar, dir)
	ledger, err := NewRestoreLedger("one")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []bool{true, false} {
		if err := ledger.Record(restoreLedgerTestPayload{Value: v}); err != nil {
			t.Fatal(err)
		}
	}
	var got restoreLedgerTestPayload
	if pending, err := ledger.Pending(&got); err != nil || !pending || got.Value {
		t.Fatalf("the last record wins: pending=%v err=%v got=%+v", pending, err, got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("exactly one file expected in the ledger dir, got %d", len(entries))
	}
}

func TestRestoreLedger_RejectsNamesThatEscapeTheDirectory(t *testing.T) {
	t.Setenv(LedgerDirEnvVar, t.TempDir())
	for _, bad := range []string{"", "../x", "a/b", `a\b`, "..", strings.Repeat("a", 200)} {
		if _, err := NewRestoreLedger(bad); err == nil {
			t.Errorf("NewRestoreLedger(%q) must fail", bad)
		}
	}
}

func TestRestoreLedger_ACorruptRecordIsAnErrorNotNothingPending(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(LedgerDirEnvVar, dir)
	ledger, err := NewRestoreLedger("corrupt")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "corrupt.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	var got restoreLedgerTestPayload
	if _, err := ledger.Pending(&got); err == nil {
		t.Fatal("a record that cannot be read must be reported: the value it names may still be changed")
	}
}

func TestLedgerDir_DefaultsToTheTempDir(t *testing.T) {
	t.Setenv(LedgerDirEnvVar, "")
	if got := LedgerDir(); !strings.HasPrefix(got, os.TempDir()) {
		t.Fatalf("LedgerDir() = %q, want it under %q", got, os.TempDir())
	}
}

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
