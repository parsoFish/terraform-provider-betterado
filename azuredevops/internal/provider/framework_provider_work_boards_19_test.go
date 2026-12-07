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

// TestFrameworkProvider_HasWorkBoards19Types asserts that the delivery plans and
// team backlogs data sources and the taskboard card settings and card rules
// resources are registered.
func TestFrameworkProvider_HasWorkBoards19Types(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement DataSources() and Resources()")

	dataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		dataSources[metaResp.TypeName] = true
	}
	resources := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		resources[metaResp.TypeName] = true
	}

	for _, name := range []string{"betterado_delivery_plans", "betterado_team_backlogs"} {
		require.True(t, dataSources[name], "framework provider must register the %s data source", name)
	}
	for _, name := range []string{"betterado_taskboard_card_settings", "betterado_taskboard_card_rules"} {
		require.True(t, resources[name], "framework provider must register the %s resource", name)
	}
}
