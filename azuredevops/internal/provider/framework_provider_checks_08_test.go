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

// checks08Types are the resources, each with a data source of the same name, that the checks-08
// package registers.
var checks08Types = []string{
	"betterado_check_task",
	"betterado_check_azure_function",
	"betterado_check_azure_monitor",
	"betterado_check_evaluate_artifact",
	"betterado_pipeline_permissions",
}

// TestFrameworkProvider_Checks08ResourcesRegistered asserts every checks-08 resource is
// registered and importable.
func TestFrameworkProvider_Checks08ResourcesRegistered(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")

	registered := map[string]resource.Resource{}
	for _, factory := range withResources.Resources(context.Background()) {
		r := factory()
		var meta resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		registered[meta.TypeName] = r
	}
	for _, name := range checks08Types {
		r, found := registered[name]
		require.True(t, found, "framework provider must register %s", name)
		_, canImport := r.(resource.ResourceWithImportState)
		require.True(t, canImport, "%s must implement ImportState", name)
	}
}

// TestFrameworkProvider_Checks08DataSourcesRegistered asserts every checks-08 data source is
// registered.
func TestFrameworkProvider_Checks08DataSourcesRegistered(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]bool{}
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		registered[meta.TypeName] = true
	}
	for _, name := range checks08Types {
		require.True(t, registered[name], "framework provider must register the data source %s", name)
	}
}
