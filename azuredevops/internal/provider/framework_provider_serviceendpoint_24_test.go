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

// TestFrameworkProvider_ServiceEndpoint24Registered asserts the Black Duck,
// Checkmarx One and Checkmarx SAST resources (with import) and their data
// sources are registered.
func TestFrameworkProvider_ServiceEndpoint24Registered(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	registeredResources := map[string]resource.Resource{}
	for _, factory := range prov.Resources(context.Background()) {
		r := factory()
		var metaResp resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registeredResources[metaResp.TypeName] = r
	}
	registeredDataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registeredDataSources[metaResp.TypeName] = true
	}

	for _, name := range []string{
		"betterado_serviceendpoint_black_duck",
		"betterado_serviceendpoint_checkmarx_one",
		"betterado_serviceendpoint_checkmarx_sast",
	} {
		r, found := registeredResources[name]
		require.True(t, found, "%s must be registered in Resources()", name)
		_, canImport := r.(resource.ResourceWithImportState)
		require.True(t, canImport, "%s must support import", name)
		require.True(t, registeredDataSources[name], "%s must be registered in DataSources()", name)
	}
}
