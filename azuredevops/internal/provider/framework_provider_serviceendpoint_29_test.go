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

// TestFrameworkProvider_HasServiceEndpoint29 asserts the Python download and
// upload, Subversion, share, types and OAuth configurations service endpoint
// resources and data sources are registered.
func TestFrameworkProvider_HasServiceEndpoint29(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	resources := map[string]resource.Resource{}
	for _, factory := range withResources.Resources(context.Background()) {
		r := factory()
		var meta resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		resources[meta.TypeName] = r
	}
	dataSources := map[string]bool{}
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		dataSources[meta.TypeName] = true
	}

	for _, name := range []string{
		"betterado_serviceendpoint_python_download",
		"betterado_serviceendpoint_python_upload",
		"betterado_serviceendpoint_subversion",
		"betterado_serviceendpoint_share",
	} {
		r, found := resources[name]
		require.True(t, found, "%s must be registered in Resources()", name)
		_, canImport := r.(resource.ResourceWithImportState)
		require.True(t, canImport, "%s must implement ImportState", name)
	}
	for _, name := range []string{
		"betterado_serviceendpoint_python_download",
		"betterado_serviceendpoint_python_upload",
		"betterado_serviceendpoint_subversion",
		"betterado_serviceendpoint_types",
		"betterado_serviceendpoint_oauth_configurations",
	} {
		require.True(t, dataSources[name], "%s must be registered in DataSources()", name)
	}
	require.False(t, dataSources["betterado_serviceendpoint_share"], "share is a resource only")
}
