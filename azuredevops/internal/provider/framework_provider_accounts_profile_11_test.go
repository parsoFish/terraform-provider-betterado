//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/stretchr/testify/require"

	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
)

// TestFrameworkProvider_HasAccountsProfile11Objects asserts the
// collection avatar and collection properties resources and the collection
// avatar data source are registered (and implement import), and that the
// collection resource is held back.
func TestFrameworkProvider_HasAccountsProfile11Objects(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	resources := map[string]bool{}
	for _, factory := range withResources.Resources(context.Background()) {
		r := factory()
		var meta resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		_, canImport := r.(resource.ResourceWithImportState)
		resources[meta.TypeName] = canImport
	}
	for _, name := range []string{"betterado_collection_avatar", "betterado_collection_properties"} {
		canImport, found := resources[name]
		require.True(t, found, "%s must be registered in Resources()", name)
		require.True(t, canImport, "%s must implement ImportState", name)
	}
	_, found := resources["betterado_collection"]
	require.False(t, found, "betterado_collection is held back and must not be registered in Resources()")

	dataSources := map[string]bool{}
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		dataSources[meta.TypeName] = true
	}
	require.True(t, dataSources["betterado_collection_avatar"], "betterado_collection_avatar must be registered in DataSources()")
}
