//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasWorkBoards17Types asserts that the board chart and team iteration
// days off resources, and the three data sources of this package, are registered.
func TestFrameworkProvider_HasWorkBoards17Types(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	resources := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		resources[metaResp.TypeName] = true
	}
	for _, name := range []string{"betterado_board_chart", "betterado_team_iteration_days_off"} {
		require.True(t, resources[name], "framework provider must register the %s resource", name)
	}

	dataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		dataSources[metaResp.TypeName] = true
	}
	for _, name := range []string{"betterado_board_chart", "betterado_team_iteration_days_off", "betterado_board_column_suggested_values"} {
		require.True(t, dataSources[name], "framework provider must register the %s data source", name)
	}
}
