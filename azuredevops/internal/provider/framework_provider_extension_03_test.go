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

// TestFrameworkProvider_HasExtension03Objects asserts the extension data
// document resource (with import) and the six extension management data
// sources are registered.
func TestFrameworkProvider_HasExtension03Objects(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok)
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok)

	resources := map[string]resource.Resource{}
	for _, factory := range withResources.Resources(context.Background()) {
		r := factory()
		var meta resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		resources[meta.TypeName] = r
	}
	docResource, found := resources["betterado_extension_data_document"]
	require.True(t, found, "betterado_extension_data_document must be registered in Resources()")
	_, canImport := docResource.(resource.ResourceWithImportState)
	require.True(t, canImport, "betterado_extension_data_document must implement ImportState")

	dataSources := map[string]bool{}
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		dataSources[meta.TypeName] = true
	}
	for _, name := range []string{
		"betterado_extension_data_document",
		"betterado_extension_data_collection",
		"betterado_extension_audit_log",
		"betterado_extension_authorization",
		"betterado_extension_policy",
		"betterado_extension_requests",
	} {
		require.True(t, dataSources[name], "%s must be registered in DataSources()", name)
	}
}
