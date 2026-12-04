//go:build all || resource_branchpolicy_scope

package branch

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFlattenScopesFramework_ReadsObjectEntries(t *testing.T) {
	raw := map[string]interface{}{
		"scope": []interface{}{
			map[string]interface{}{"repositoryId": "r1", "refName": "refs/heads/main", "matchKind": "Exact"},
			map[string]interface{}{"matchKind": "DefaultBranch"},
		},
	}
	list, diags := flattenScopesFramework(context.Background(), raw)
	require.False(t, diags.HasError(), "%v", diags)

	var got []scopeModel
	require.False(t, list.ElementsAs(context.Background(), &got, false).HasError())
	require.Len(t, got, 2)
	assert.Equal(t, "r1", got[0].RepositoryID.ValueString())
	assert.Equal(t, "refs/heads/main", got[0].RepositoryRef.ValueString())
	assert.Equal(t, "Exact", got[0].MatchType.ValueString())
	assert.Equal(t, "", got[1].RepositoryID.ValueString())
	assert.Equal(t, "DefaultBranch", got[1].MatchType.ValueString())
}

// A scope element the service returns as anything but a JSON object used to
// panic the provider (an unchecked type assertion) during every branch policy read.
func TestFlattenScopesFramework_NonObjectEntryIsADiagnosticNotAPanic(t *testing.T) {
	for name, element := range map[string]interface{}{
		"string": "refs/heads/main",
		"number": float64(7),
		"null":   nil,
		"array":  []interface{}{"a"},
		"bool":   true,
	} {
		t.Run(name, func(t *testing.T) {
			raw := map[string]interface{}{
				"scope": []interface{}{
					map[string]interface{}{"repositoryId": "r1"},
					element,
				},
			}
			var diags interface{ HasError() bool }
			require.NotPanics(t, func() {
				_, d := flattenScopesFramework(context.Background(), raw)
				diags = d
			})
			require.True(t, diags.HasError(), "a malformed scope entry must be reported")
		})
	}
}

func TestFlattenScopesFramework_AbsentOrNonListScopeIsEmpty(t *testing.T) {
	for name, raw := range map[string]map[string]interface{}{
		"absent":   {},
		"null":     {"scope": nil},
		"not list": {"scope": "x"},
	} {
		t.Run(name, func(t *testing.T) {
			list, diags := flattenScopesFramework(context.Background(), raw)
			require.False(t, diags.HasError(), "%v", diags)
			assert.False(t, list.IsNull())
			assert.Empty(t, list.Elements())
		})
	}
}
