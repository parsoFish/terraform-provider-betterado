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

// TestFrameworkProvider_HasRelease04ResourcesAndDataSources asserts the release settings resource
// and data source are registered.
func TestFrameworkProvider_HasRelease04ResourcesAndDataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	registeredResources := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var resp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		registeredResources[resp.TypeName] = true
	}
	require.True(t, registeredResources["betterado_release_settings"], "betterado_release_settings must be registered in Resources()")

	registeredDataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var resp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		registeredDataSources[resp.TypeName] = true
	}
	require.True(t, registeredDataSources["betterado_release_settings"], "betterado_release_settings must be registered in DataSources()")
}
