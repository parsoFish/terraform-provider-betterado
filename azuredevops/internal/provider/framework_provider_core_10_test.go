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

// TestFrameworkProvider_HasCore10Objects asserts the proxy and tag definition
// resources and the project history, proxies and tag definitions data sources
// are registered, and that the resources implement import.
func TestFrameworkProvider_HasCore10Objects(t *testing.T) {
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
	for _, name := range []string{"betterado_proxy", "betterado_tag_definition"} {
		canImport, found := resources[name]
		require.True(t, found, "%s must be registered in Resources()", name)
		require.True(t, canImport, "%s must implement ImportState", name)
	}

	dataSources := map[string]bool{}
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		dataSources[meta.TypeName] = true
	}
	for _, name := range []string{"betterado_project_history", "betterado_proxies", "betterado_tag_definitions"} {
		require.True(t, dataSources[name], "%s must be registered in DataSources()", name)
	}
}
