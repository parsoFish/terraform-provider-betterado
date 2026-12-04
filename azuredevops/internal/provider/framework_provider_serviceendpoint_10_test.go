//go:build all

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_RegistersExternalTFSServiceEndpoint asserts the External
// TFS service endpoint resource and its data source are registered.
func TestFrameworkProvider_RegistersExternalTFSServiceEndpoint(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	const typeName = "betterado_serviceendpoint_externaltfs"

	resources := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var meta resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		resources[meta.TypeName] = true
	}
	require.True(t, resources[typeName], "%s resource must be registered", typeName)

	dataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		dataSources[meta.TypeName] = true
	}
	require.True(t, dataSources[typeName], "%s data source must be registered", typeName)
}
