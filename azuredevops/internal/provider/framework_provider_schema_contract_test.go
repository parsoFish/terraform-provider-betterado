//go:build all || provider_framework

package provider_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_SchemaContract holds AGENTS.md rule 2: the provider's
// schema is compared with the committed baseline (testdata/schema_baseline.txt).
// A removed type, attribute or block, a changed type, an optional or computed
// attribute made required, a new required attribute, a changed nesting or a
// lost sensitive mark fails the test, naming each path. An addition passes the
// compatibility check but leaves the baseline stale, which also fails, so the
// baseline diff is part of the change under review.
//
// To record a schema change:
//
//	UPDATE_SCHEMA_BASELINE=1 go test -tags all -count=1 -run TestFrameworkProvider_SchemaContract ./azuredevops/internal/provider/
func TestFrameworkProvider_SchemaContract(t *testing.T) {
	current := currentSchemaContract(t)

	if os.Getenv(schemaContractUpdateEnv) == "1" {
		writeSchemaContractBaseline(t, current)
		t.Logf("baseline rewritten: %d lines", len(current))
		return
	}

	res := compareSchemaContract(readSchemaContractBaseline(t), current, readSchemaContractAllowList(t))
	for _, a := range res.Allowed {
		t.Logf("allowed break: %s", a)
	}
	require.Empty(t, res.Breaks, "%s", schemaContractFailureMessage(res))
	require.Empty(t, res.Stale, "%s", schemaContractFailureMessage(res))
}
