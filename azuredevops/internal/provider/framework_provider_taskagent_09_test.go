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

// TestFrameworkProvider_HasAgentPoolMaintenanceDefinitionResourceAndDataSource
// asserts betterado_agent_pool_maintenance_definition is registered both as a
// resource and as a data source.
func TestFrameworkProvider_HasAgentPoolMaintenanceDefinitionResourceAndDataSource(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	foundResource := false
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		if metaResp.TypeName == "betterado_agent_pool_maintenance_definition" {
			foundResource = true
		}
	}
	require.True(t, foundResource, "framework provider must register the betterado_agent_pool_maintenance_definition resource")

	foundDataSource := false
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		if metaResp.TypeName == "betterado_agent_pool_maintenance_definition" {
			foundDataSource = true
		}
	}
	require.True(t, foundDataSource, "framework provider must register the betterado_agent_pool_maintenance_definition data source")
}
