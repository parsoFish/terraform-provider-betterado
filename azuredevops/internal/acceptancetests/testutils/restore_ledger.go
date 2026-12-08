package testutils

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// LedgerDirEnvVar names an optional directory for restore ledgers; without it
// they live under the system temp directory.
const LedgerDirEnvVar = "AZDO_TEST_LEDGER_DIR"

const ledgerDirName = "betterado-acc-ledger"

// ledgerNameRE keeps a ledger name a single file name.
var ledgerNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// LedgerDir returns the directory restore ledgers are written to.
func LedgerDir() string {
	if dir := os.Getenv(LedgerDirEnvVar); dir != "" {
		return dir
	}
	return filepath.Join(os.TempDir(), ledgerDirName)
}

// RestoreLedger is a durable note of what a live acceptance test is about to
// change in an organisation-wide setting. The test records the prior value
// before its first write and clears the note once the value is back and read
// back. A test process that dies in between leaves the note behind, and the
// next run of the same test finds it and puts the value back before it starts:
// outside Terraform only GET requests are allowed, so a re-run is the restore.
type RestoreLedger struct {
	path string
}

// NewRestoreLedger returns the ledger of one setting. The name identifies the
// setting (for example "organization-policy-Policy.AllowRequestAccessToken").
func NewRestoreLedger(name string) (*RestoreLedger, error) {
	if !ledgerNameRE.MatchString(name) || name == ".." {
		return nil, fmt.Errorf("restore ledger name %q must be a plain file name of letters, digits, dot, dash and underscore", name)
	}
	return &RestoreLedger{path: filepath.Join(LedgerDir(), name+".json")}, nil
}

// Record writes the payload, replacing any earlier record. The write goes to a
// temporary file that is renamed over the record, so a record is whole or absent.
func (l *RestoreLedger) Record(payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encoding the restore record: %w", err)
	}
	dir := filepath.Dir(l.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating the ledger directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".record-*")
	if err != nil {
		return fmt.Errorf("creating the restore record: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("writing the restore record: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("syncing the restore record: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("closing the restore record: %w", err)
	}
	if err := os.Rename(tmpName, l.path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("storing the restore record: %w", err)
	}
	return nil
}

// Pending reads the record into the target and reports whether there is one. A record
// that cannot be read is an error: the setting it names may still be changed.
func (l *RestoreLedger) Pending(into any) (bool, error) {
	data, err := os.ReadFile(l.path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading the restore record %s: %w", l.path, err)
	}
	if err := json.Unmarshal(data, into); err != nil {
		return false, fmt.Errorf("the restore record %s cannot be read, check the setting it names by hand: %w", l.path, err)
	}
	return true, nil
}

// Clear removes the record; clearing a ledger with no record is not an error.
func (l *RestoreLedger) Clear() error {
	if err := os.Remove(l.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("removing the restore record %s: %w", l.path, err)
	}
	return nil
}

// RunTagNamePrefix returns the prefix every fixture name of this run carries
// ("test-acc-<tag>-"). It reports false when no valid tag is set, because then
// this run's fixtures cannot be told from another run's and nothing may be
// removed by name.
func RunTagNamePrefix() (string, bool) {
	tag := os.Getenv(RunTagEnvVar)
	if !runTagRE.MatchString(tag) {
		return "", false
	}
	return fixtureNamePrefix + tag + "-", true
}
