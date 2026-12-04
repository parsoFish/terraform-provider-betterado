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

// TestFrameworkProvider_HasTaskAgent08AgentCloud asserts the agent cloud
// resource (with import) and data source are registered.
func TestFrameworkProvider_HasTaskAgent08AgentCloud(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	found := false
	for _, factory := range withResources.Resources(context.Background()) {
		r := factory()
		var meta resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		if meta.TypeName != "betterado_agent_cloud" {
			continue
		}
		found = true
		_, canImport := r.(resource.ResourceWithImportState)
		require.True(t, canImport, "betterado_agent_cloud must implement ImportState")
	}
	require.True(t, found, "betterado_agent_cloud must be registered in Resources()")

	found = false
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		if meta.TypeName == "betterado_agent_cloud" {
			found = true
		}
	}
	require.True(t, found, "betterado_agent_cloud must be registered in DataSources()")
}
