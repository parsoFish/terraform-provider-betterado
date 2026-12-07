//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasReleaseReadDataSources asserts the five read-only release data
// sources are each registered exactly once and have a valid schema (release-219, release-254,
// release-236, release-191, release-247).
func TestFrameworkProvider_HasReleaseReadDataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	wanted := map[string]int{
		"betterado_release_approvals":                        0,
		"betterado_release_artifact_types":                   0,
		"betterado_release_changes":                          0,
		"betterado_release_definition_environment_templates": 0,
		"betterado_release_definition_environments":          0,
	}
	ctx := context.Background()
	for _, factory := range prov.DataSources(ctx) {
		ds := factory()
		var metaResp datasource.MetadataResponse
		ds.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		if _, isWanted := wanted[metaResp.TypeName]; !isWanted {
			continue
		}
		wanted[metaResp.TypeName]++

		var schemaResp datasource.SchemaResponse
		ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
		require.False(t, schemaResp.Diagnostics.HasError(), "%s schema: %v", metaResp.TypeName, schemaResp.Diagnostics)
		require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError(), "%s schema is not a valid implementation", metaResp.TypeName)
	}
	for name, n := range wanted {
		require.Equal(t, 1, n, "%s must be registered once in DataSources()", name)
	}
}
