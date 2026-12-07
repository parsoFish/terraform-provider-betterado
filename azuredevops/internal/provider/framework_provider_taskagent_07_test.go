//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_AgentPoolsDataSourceOffersFilters asserts that
// betterado_agent_pools is registered with its filter inputs.
func TestFrameworkProvider_AgentPoolsDataSourceOffersFilters(t *testing.T) {
	prov, ok := frameworkprovider.NewFrameworkProvider("test").(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	found := false
	for _, factory := range prov.DataSources(context.Background()) {
		d := factory()
		var metaResp datasource.MetadataResponse
		d.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		if metaResp.TypeName != "betterado_agent_pools" {
			continue
		}
		found = true
		var schemaResp datasource.SchemaResponse
		d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
		require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
		for _, name := range []string{"name", "pool_type", "action_filter", "properties", "ids"} {
			attr, has := schemaResp.Schema.Attributes[name]
			require.True(t, has, "betterado_agent_pools must offer the %s filter", name)
			require.True(t, attr.IsOptional(), "%s is an input", name)
		}
	}
	require.True(t, found, "framework provider must register the betterado_agent_pools data source")
}
