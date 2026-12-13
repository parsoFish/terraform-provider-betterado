//go:build all || provider_framework

package provider_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

const (
	schemaContractBaselineFile  = "schema_baseline.txt"
	schemaContractAllowListFile = "schema_breaks_allowed.txt"
	// schemaContractUpdateEnv, set to 1, makes the contract test rewrite the baseline.
	schemaContractUpdateEnv = "UPDATE_SCHEMA_BASELINE"

	schemaContractRegenerate = "UPDATE_SCHEMA_BASELINE=1 go test -tags all -count=1 -run TestFrameworkProvider_SchemaContract ./azuredevops/internal/provider/"

	schemaContractHeader = `Schema contract baseline (AGENTS.md rule 2). One line per attribute path:
kind type_name path type flags nesting. Flags: req opt comp sens wo. A "." path is the type itself (version=N).
Generated, do not edit. Regenerate after a deliberate schema change and commit the diff:
` + schemaContractRegenerate
)

// currentSchemaContract is every schema the provider serves, as entries: the
// provider's own, each resource and each data source.
func currentSchemaContract(t *testing.T) []schemaContractEntry {
	t.Helper()
	server := providerserver.NewProtocol6(frameworkprovider.NewFrameworkProvider("test"))()
	resp, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	require.NoError(t, err)
	for _, d := range resp.Diagnostics {
		require.NotEqual(t, tfprotov6.DiagnosticSeverityError, d.Severity, "%s: %s", d.Summary, d.Detail)
	}
	require.NotNil(t, resp.Provider)

	entries := flattenSchemaContract(schemaContractKindProvider, "betterado", resp.Provider)
	for name, s := range resp.ResourceSchemas {
		entries = append(entries, flattenSchemaContract(schemaContractKindResource, name, s)...)
	}
	for name, s := range resp.DataSourceSchemas {
		entries = append(entries, flattenSchemaContract(schemaContractKindDataSource, name, s)...)
	}
	return sortSchemaContractEntries(entries)
}

func schemaContractTestdataPath(name string) string {
	return filepath.Join("testdata", name)
}

func readSchemaContractBaseline(t *testing.T) []schemaContractEntry {
	t.Helper()
	raw, err := os.ReadFile(schemaContractTestdataPath(schemaContractBaselineFile))
	require.NoError(t, err, "missing baseline: regenerate with\n  %s", schemaContractRegenerate)
	entries, err := parseSchemaContractBaseline(string(raw))
	require.NoError(t, err)
	return entries
}

func readSchemaContractAllowList(t *testing.T) []schemaContractAllowed {
	t.Helper()
	raw, err := os.ReadFile(schemaContractTestdataPath(schemaContractAllowListFile))
	require.NoError(t, err)
	allow, err := parseSchemaContractAllowList(string(raw))
	require.NoError(t, err)
	return allow
}

func writeSchemaContractBaseline(t *testing.T, entries []schemaContractEntry) {
	t.Helper()
	text := renderSchemaContractBaseline(schemaContractHeader, entries)
	require.NoError(t, os.MkdirAll("testdata", 0o755))
	require.NoError(t, os.WriteFile(schemaContractTestdataPath(schemaContractBaselineFile), []byte(text), 0o644)) //nolint:gosec // a committed, non-secret test fixture
}

// schemaContractFailureMessage is what the test prints for a failed comparison.
func schemaContractFailureMessage(res schemaContractResult) string {
	var msg string
	if len(res.Breaks) > 0 {
		msg += fmt.Sprintf("%d schema break(s) against the baseline. Between major versions nothing is removed, renamed, retyped or newly required (AGENTS.md rule 2).\nRestore the schema, or, for a break made deliberately in a major version, add an entry with a reason to testdata/%s.\n", len(res.Breaks), schemaContractAllowListFile)
		for _, b := range res.Breaks {
			msg += "  BREAK " + b.String() + "\n"
		}
	}
	if len(res.Stale) > 0 {
		msg += fmt.Sprintf("The baseline is stale: %d line(s) differ from the provider's schema (additions, relaxations and permitted breaks must be recorded so the change shows in review). Regenerate and commit the diff:\n  %s\n", len(res.Stale), schemaContractRegenerate)
		const shown = 40
		for i, l := range res.Stale {
			if i == shown {
				msg += fmt.Sprintf("  ... and %d more\n", len(res.Stale)-shown)
				break
			}
			msg += "  " + l + "\n"
		}
	}
	return msg
}
