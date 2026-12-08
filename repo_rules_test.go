package main

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// maxHandWrittenGoLines is AGENTS.md "Provider rules" rule 8: hand-written Go files stay under it.
const maxHandWrittenGoLines = 800

// generatedHeader is the marker the Go toolchain documents for generated files.
var generatedHeader = regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`)

// repoRulesSkippedDirs are not part of the hand-written tree.
var repoRulesSkippedDirs = map[string]bool{
	"vendor":       true,
	"third_party":  true,
	".git":         true,
	"node_modules": true,
	".terraform":   true,
	".forge":       true,
}

// repoRulesGoFileLines returns the line count of a Go file and whether it carries the
// generated-code header before its package clause.
func repoRulesGoFileLines(path string) (lines int, generated bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false, err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	pastPackage := false
	for sc.Scan() {
		line := sc.Text()
		lines++
		if pastPackage {
			continue
		}
		if generatedHeader.MatchString(line) {
			generated = true
		}
		if strings.HasPrefix(line, "package ") {
			pastPackage = true
		}
	}
	return lines, generated, sc.Err()
}

// TestRepoRule8HandWrittenGoFilesUnder800Lines fails, listing every offending file, when a
// non-generated .go file outside vendor/ and third_party/ has more than 800 lines.
func TestRepoRule8HandWrittenGoFilesUnder800Lines(t *testing.T) {
	var offenders []string
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if repoRulesSkippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		lines, generated, err := repoRulesGoFileLines(path)
		if err != nil {
			return err
		}
		if !generated && lines > maxHandWrittenGoLines {
			offenders = append(offenders, fmt.Sprintf("%s: %d lines", path, lines))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking the tree: %v", err)
	}
	sort.Strings(offenders)
	if len(offenders) > 0 {
		t.Fatalf("hand-written Go files over %d lines (AGENTS.md rule 8):\n  %s",
			maxHandWrittenGoLines, strings.Join(offenders, "\n  "))
	}
}
