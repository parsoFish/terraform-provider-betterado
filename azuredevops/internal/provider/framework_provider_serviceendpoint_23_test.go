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

// TestFrameworkProvider_HasServiceEndpoint23 asserts that the visual studio
// marketplace, Artifactory and Azure DevOps service endpoint resources are
// registered and implement import, and that each has a registered data source.
func TestFrameworkProvider_HasServiceEndpoint23(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	for _, typeName := range []string{
		"betterado_serviceendpoint_visualstudiomarketplace",
		"betterado_serviceendpoint_artifactory",
		"betterado_serviceendpoint_azuredevops",
	} {
		foundResource := false
		for _, factory := range withResources.Resources(context.Background()) {
			r := factory()
			var meta resource.MetadataResponse
			r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			if meta.TypeName != typeName {
				continue
			}
			foundResource = true
			_, canImport := r.(resource.ResourceWithImportState)
			require.True(t, canImport, "%s must implement ImportState", typeName)
		}
		require.True(t, foundResource, "%s must be registered in Resources()", typeName)

		foundDataSource := false
		for _, factory := range withDataSources.DataSources(context.Background()) {
			var meta datasource.MetadataResponse
			factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			if meta.TypeName == typeName {
				foundDataSource = true
			}
		}
		require.True(t, foundDataSource, "%s must be registered in DataSources()", typeName)
	}
}
