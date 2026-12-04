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

// TestFrameworkProvider_ServiceEndpointAzureRM asserts that betterado_serviceendpoint_azurerm is
// registered as a resource that can be imported, and as a data source.
func TestFrameworkProvider_ServiceEndpointAzureRM(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	foundResource := false
	for _, factory := range prov.Resources(context.Background()) {
		r := factory()
		var metaResp resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		if metaResp.TypeName == "betterado_serviceendpoint_azurerm" {
			foundResource = true
			_, importable := r.(resource.ResourceWithImportState)
			require.True(t, importable, "betterado_serviceendpoint_azurerm must support terraform import")
		}
	}
	require.True(t, foundResource, "framework provider must register the betterado_serviceendpoint_azurerm resource")

	foundDataSource := false
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		if metaResp.TypeName == "betterado_serviceendpoint_azurerm" {
			foundDataSource = true
		}
	}
	require.True(t, foundDataSource, "framework provider must register the betterado_serviceendpoint_azurerm data source")
}
