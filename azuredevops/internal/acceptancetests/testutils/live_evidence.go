package testutils

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// CaptureLiveEvidence writes a real API GET response to
// <repo-root>/.forge/live-evidence/<label>.json (gitignored): the request URL, the
// time, and the response body. A person checking a live run opens that file to
// see the object the test read back, rather than trusting the test's name.
//
// Call it from a live acceptance test's Check step, while the resource still
// exists (before destroy), passing the response object you already fetched for
// the read-back assertion. Files are keyed by label, so two captures with one
// label leave only the later one. Best-effort by contract: it returns an error
// for the caller to ignore, because recording evidence must never fail a real
// assertion.
func CaptureLiveEvidence(label, url string, response interface{}) error {
	root := repoRoot()
	if root == "" {
		return nil // not in a repo checkout — nothing to capture into
	}
	dir := filepath.Join(root, ".forge", "live-evidence")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	var respStr string
	switch v := response.(type) {
	case string:
		respStr = v
	case nil:
		respStr = ""
	default:
		if b, err := json.MarshalIndent(response, "", "  "); err == nil {
			respStr = string(b)
		}
	}

	payload := map[string]interface{}{
		"label":      label,
		"url":        url,
		"capturedAt": time.Now().UTC().Format(time.RFC3339),
		"response":   respStr,
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, label+".json"), b, 0o644)
}

// repoRoot walks up from the working directory to the first directory that holds
// go.mod (the repository root). Returns "" if none is found.
func repoRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
