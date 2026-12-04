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

// TestFrameworkProvider_HasCore09ResourcesAndDataSources asserts the project
// avatar, connected service, project settings and project collection objects are
// registered, each once.
func TestFrameworkProvider_HasCore09ResourcesAndDataSources(t *testing.T) {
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
		require.False(t, resources[metaResp.TypeName], "%s is registered twice", metaResp.TypeName)
		resources[metaResp.TypeName] = true
	}
	for _, name := range []string{"betterado_project_avatar", "betterado_connected_service"} {
		require.True(t, resources[name], "%s must be registered in Resources()", name)
	}
	require.False(t, resources["betterado_project_settings"], "project settings are read-only: the service serves no write for them")

	dataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		require.False(t, dataSources[metaResp.TypeName], "%s is registered twice", metaResp.TypeName)
		dataSources[metaResp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_project_settings",
		"betterado_project_collection",
		"betterado_project_collections",
		"betterado_connected_services",
	} {
		require.True(t, dataSources[name], "%s must be registered in DataSources()", name)
	}
}
