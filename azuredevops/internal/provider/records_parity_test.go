//go:build all || provider_framework

package provider_test

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"

	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
)

// The parity records (docs/<area>-parity.md) and the gap registry (docs/gap-registry.md) are the
// release's account of what is covered and how it is proven. These tests hold them to the tree:
// an evidence column names only tests that exist, a row names only types the provider serves
// (unless it says the type was removed), and the numbers add up. They live in the repo root next
// to the provider's registration tests, because the served types come from the provider's own
// Resources() and DataSources(), which only packages under azuredevops/ may import. The repository
// root (repo_rules_test.go) cannot: Go's internal rule keeps it out. They read docs/ and the whole
// Go tree from the repository root, found by walking up to go.mod.

const (
	recordsDocsDir       = "docs"
	recordsRegistryFile  = "gap-registry.md"
	recordsRemovedStatus = "removed before 3.0.0"
	recordsItemCells     = 7 // ID | Target | Attribute | Kind | Status | Detail | Tests
	recordsRuledOutCells = 5 // ID | Target | API reference | Class | Reason
)

// recordsSkippedDirs are not searched for tests: dependencies and tool state.
var recordsSkippedDirs = map[string]bool{
	"vendor": true, ".git": true, "node_modules": true, ".terraform": true, ".forge": true,
}

var (
	recordsTestFunc    = regexp.MustCompile(`(?m)^func (\w+)\(`)
	recordsIdentifier  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	recordsTypeName    = regexp.MustCompile(`betterado_[a-z0-9_]+`)
	recordsStatusLabel = map[string]string{
		"implemented":                    "implemented",
		"implemented, not live-verified": "not live-verified",
		"not a gap":                      "not a gap",
		"out of scope":                   "out of scope",
		"blocked":                        "blocked",
		recordsRemovedStatus:             "removed",
		"ruled out of scope by the operator (2026-12-04)": "ruled out",
	}
)

// recordsClaimsCoverage are the statuses that say the Target type is in the provider.
var recordsClaimsCoverage = map[string]bool{
	"implemented":                    true,
	"implemented, not live-verified": true,
}

// recordsRow is one table row of a parity record.
type recordsRow struct {
	file    string
	line    int
	section string // "items" or "ruled out"
	cells   []string
}

func (r recordsRow) where() string {
	return fmt.Sprintf("%s:%d %s", filepath.Base(r.file), r.line, r.cells[0])
}

// recordsSplitRow splits a markdown table row on its unescaped pipes.
func recordsSplitRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	var cells []string
	var cur strings.Builder
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		if runes[i] == '\\' && i+1 < len(runes) && runes[i+1] == '|' {
			cur.WriteRune('|')
			i++
			continue
		}
		if runes[i] == '|' {
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteRune(runes[i])
	}
	return append(cells, strings.TrimSpace(cur.String()))
}

// recordsRepoRoot returns the directory holding go.mod, found from the test's working directory.
func recordsRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("working directory: %v", err)
	}
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test's working directory")
		}
		dir = parent
	}
}

// recordsParityFiles returns the parity record paths, sorted.
func recordsParityFiles(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(recordsRepoRoot(t), recordsDocsDir, "*-parity.md"))
	if err != nil {
		t.Fatalf("listing the parity records: %v", err)
	}
	if len(files) == 0 {
		t.Fatalf("no parity records under %s", recordsDocsDir)
	}
	sort.Strings(files)
	return files
}

// recordsReadRows returns the item rows and the ruled-out rows of one parity record, and the
// counts its own "Status | Items" table states.
func recordsReadRows(t *testing.T, path string) (rows []recordsRow, stated map[string]int) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	stated = map[string]int{}
	section := ""
	for i, line := range strings.Split(string(raw), "\n") {
		switch {
		case strings.HasPrefix(line, "## Items"):
			section = "items"
			continue
		case strings.HasPrefix(line, "## Ruled out of scope"):
			section = "ruled out"
			continue
		case strings.HasPrefix(line, "## "):
			section = ""
			continue
		}
		if !strings.HasPrefix(line, "| ") {
			continue
		}
		cells := recordsSplitRow(line)
		if section == "" {
			if len(cells) == 2 {
				if n, convErr := strconv.Atoi(cells[1]); convErr == nil {
					stated[cells[0]] = n
				}
			}
			continue
		}
		want := recordsItemCells
		if section == "ruled out" {
			want = recordsRuledOutCells
		}
		if len(cells) != want {
			t.Errorf("%s:%d: %d cells in a %s row, want %d", path, i+1, len(cells), section, want)
			continue
		}
		if cells[0] == "ID" || strings.HasPrefix(cells[0], "---") {
			continue
		}
		rows = append(rows, recordsRow{file: path, line: i + 1, section: section, cells: cells})
	}
	return rows, stated
}

// recordsDefinedFuncs returns every top-level function name in the Go files of the tree
// (the vendor directory excluded: it holds no tests of this repository).
func recordsDefinedFuncs(t *testing.T) map[string]bool {
	t.Helper()
	defined := map[string]bool{}
	err := filepath.WalkDir(recordsRepoRoot(t), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if recordsSkippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		src, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		for _, m := range recordsTestFunc.FindAllSubmatch(src, -1) {
			defined[string(m[1])] = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking the tree: %v", err)
	}
	return defined
}

// recordsServedTypes reads the resource and data source type names from the provider's own
// registration functions.
func recordsServedTypes(t *testing.T) (resources, dataSources map[string]bool) {
	t.Helper()
	prov, ok := frameworkprovider.NewFrameworkProvider("test").(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	if !ok {
		t.Fatal("the framework provider must implement Resources() and DataSources()")
	}
	resources, dataSources = map[string]bool{}, map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var meta resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		resources[meta.TypeName] = true
	}
	for _, factory := range prov.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		dataSources[meta.TypeName] = true
	}
	return resources, dataSources
}

// recordsNamedTypes returns the provider type names a Target cell names, and whether the cell says
// the type is a data source only or a resource only (both false when it does not say, or says
// both). A name ending in an underscore or an asterisk is a family wildcard, not a type.
func recordsNamedTypes(target string) (names []string, dataOnly, resourceOnly bool) {
	for _, loc := range recordsTypeName.FindAllStringIndex(target, -1) {
		name := target[loc[0]:loc[1]]
		if strings.HasSuffix(name, "_") || strings.HasPrefix(target[loc[1]:], "*") {
			continue
		}
		names = append(names, name)
	}
	words := recordsTypeName.ReplaceAllString(target, "")
	hasData := strings.Contains(words, "data source") || strings.Contains(words, "data.")
	hasResource := strings.Contains(words, "resource")
	return names, hasData && !hasResource && len(names) == 1, hasResource && !hasData && len(names) == 1
}

// TestParityRecordsCiteOnlyTestsThatExist fails, listing every entry of an evidence (Tests) column
// that is not the bare name of a function defined as `func <Name>(` somewhere in the tree. An
// entry that carries a note, a subtest path, a wildcard or a package prefix is malformed: cite the
// function, and put the note in the Detail column.
func TestParityRecordsCiteOnlyTestsThatExist(t *testing.T) {
	defined := recordsDefinedFuncs(t)
	var problems []string
	for _, file := range recordsParityFiles(t) {
		rows, _ := recordsReadRows(t, file)
		for _, row := range rows {
			if row.section != "items" || strings.TrimSpace(row.cells[6]) == "" {
				continue
			}
			for _, entry := range strings.Split(row.cells[6], ",") {
				entry = strings.TrimSpace(entry)
				switch {
				case entry == "":
					problems = append(problems, row.where()+": empty entry in the Tests column")
				case !recordsIdentifier.MatchString(entry):
					problems = append(problems, fmt.Sprintf("%s: %q is not a bare function name (no notes, subtests, wildcards or package prefix)", row.where(), entry))
				case !defined[entry]:
					problems = append(problems, fmt.Sprintf("%s: %s is not defined as func %s( anywhere in the tree", row.where(), entry, entry))
				}
			}
		}
	}
	if len(problems) > 0 {
		t.Fatalf("%d evidence entries do not name a test of this tree:\n  %s", len(problems), strings.Join(problems, "\n  "))
	}
}

// TestParityRecordsNameOnlyServedTypes fails, listing every row whose Target names a betterado type
// the provider does not register, when the row's status says the type is implemented. A row that
// names a removed type has the status "removed before 3.0.0"; a row for an item that was ruled out
// of scope or never built names a type that does not exist, and is not held to the served list. The served types are read from the provider's own
// Resources() and DataSources(), never from a list kept here.
func TestParityRecordsNameOnlyServedTypes(t *testing.T) {
	resources, dataSources := recordsServedTypes(t)
	var problems []string
	for _, file := range recordsParityFiles(t) {
		rows, _ := recordsReadRows(t, file)
		for _, row := range rows {
			// Only a row that says the type exists is held to the served list: an
			// out-of-scope, blocked or not-a-gap row names a type that was never built.
			if row.section != "items" || !recordsClaimsCoverage[row.cells[4]] {
				continue
			}
			names, dataOnly, resourceOnly := recordsNamedTypes(row.cells[1])
			if !dataOnly && !resourceOnly && len(names) == 1 {
				// The Target does not say which; the Kind of the item does, for the kinds that
				// belong to one side.
				switch row.cells[3] {
				case "missing-resource", "missing-import":
					resourceOnly = true
				case "missing-data-source":
					dataOnly = true
				}
			}
			for _, name := range names {
				served := resources[name] || dataSources[name]
				switch {
				case dataOnly:
					served = dataSources[name]
				case resourceOnly:
					served = resources[name]
				}
				if !served {
					problems = append(problems, fmt.Sprintf("%s: %s is not served (status %q)", row.where(), name, row.cells[4]))
				}
			}
		}
	}
	if len(problems) > 0 {
		t.Fatalf("%d rows name a type the provider does not serve; re-point the row or mark it %q:\n  %s",
			len(problems), recordsRemovedStatus, strings.Join(problems, "\n  "))
	}
}

// TestParityRecordsRemovedRowsSayWhy holds the shape of a "removed before 3.0.0" row: its Detail
// says the type was removed and what covers the item now (or that nothing does), and it cites no
// test (the tests went with the type).
func TestParityRecordsRemovedRowsSayWhy(t *testing.T) {
	var problems []string
	for _, file := range recordsParityFiles(t) {
		rows, _ := recordsReadRows(t, file)
		for _, row := range rows {
			if row.section != "items" || row.cells[4] != recordsRemovedStatus {
				continue
			}
			if !strings.Contains(row.cells[5], "Removed before 3.0.0") {
				problems = append(problems, row.where()+`: the Detail does not begin "Removed before 3.0.0"`)
			}
			if row.cells[6] != "" {
				problems = append(problems, row.where()+": a removed row cites tests that went with the type")
			}
		}
	}
	if len(problems) > 0 {
		t.Fatalf("%s", strings.Join(problems, "\n"))
	}
}

// TestParityRecordCountsAddUp holds each record's own status table to its rows, and the gap
// registry's area table to the records: Implemented, Not live-verified, Not a gap, Removed and
// Blocked are the record's counts, and Out of scope is the record's out-of-scope rows plus the
// items the operator ruled out of scope.
func TestParityRecordCountsAddUp(t *testing.T) {
	type counts [6]int // implemented, not live-verified, not a gap, out of scope, blocked, removed
	order := []string{"implemented", "not live-verified", "not a gap", "out of scope", "blocked", "removed"}
	want := map[string]counts{}
	var problems []string
	for _, file := range recordsParityFiles(t) {
		rows, stated := recordsReadRows(t, file)
		var got counts
		ruledOut := 0
		for _, row := range rows {
			if row.section == "ruled out" {
				ruledOut++
				continue
			}
			label, known := recordsStatusLabel[row.cells[4]]
			if !known || label == "ruled out" {
				problems = append(problems, fmt.Sprintf("%s: unknown status %q", row.where(), row.cells[4]))
				continue
			}
			for i, name := range order {
				if name == label {
					got[i]++
				}
			}
		}
		for status, label := range recordsStatusLabel {
			n := stated[status]
			switch {
			case label == "ruled out":
				if n != ruledOut {
					problems = append(problems, fmt.Sprintf("%s: states %d ruled-out items, has %d", file, n, ruledOut))
				}
			default:
				for i, name := range order {
					if name == label && n != got[i] {
						problems = append(problems, fmt.Sprintf("%s: states %d %q rows, has %d", file, n, status, got[i]))
					}
				}
			}
		}
		got[3] += ruledOut
		want[strings.TrimSuffix(filepath.Base(file), "-parity.md")] = got
	}

	registry, err := os.ReadFile(filepath.Join(recordsRepoRoot(t), recordsDocsDir, recordsRegistryFile))
	if err != nil {
		t.Fatalf("reading the gap registry: %v", err)
	}
	seen := map[string]bool{}
	var total counts
	inAreas := false
	for _, line := range strings.Split(string(registry), "\n") {
		if strings.HasPrefix(line, "## ") {
			inAreas = strings.HasPrefix(line, "## Areas")
			continue
		}
		if !inAreas || !strings.HasPrefix(line, "| ") {
			continue
		}
		cells := recordsSplitRow(line)
		if len(cells) != 8 || cells[0] == "Area" || strings.HasPrefix(cells[0], "---") {
			continue
		}
		var row counts
		for i := range row {
			n, convErr := strconv.Atoi(strings.Trim(cells[2+i], "*"))
			if convErr != nil {
				problems = append(problems, fmt.Sprintf("gap registry %s: %q is not a number", cells[0], cells[2+i]))
			}
			row[i] = n
		}
		if cells[0] == "**Total**" {
			if row != total {
				problems = append(problems, fmt.Sprintf("gap registry total row is %v, the area rows add up to %v (%s)", row, total, strings.Join(order, ", ")))
			}
			continue
		}
		start := strings.Index(cells[1], "(./")
		end := strings.Index(cells[1], ")")
		if start < 0 || end < start {
			problems = append(problems, fmt.Sprintf("gap registry %s: no link to a record", cells[0]))
			continue
		}
		area := strings.TrimSuffix(cells[1][start+3:end], "-parity.md")
		seen[area] = true
		if row != want[area] {
			problems = append(problems, fmt.Sprintf("gap registry %s: %v, its record has %v (%s)", cells[0], row, want[area], strings.Join(order, ", ")))
		}
		for i := range total {
			total[i] += row[i]
		}
	}
	for area := range want {
		if !seen[area] {
			problems = append(problems, fmt.Sprintf("gap registry has no row for %s-parity.md", area))
		}
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		t.Fatalf("%s", strings.Join(problems, "\n"))
	}
}
