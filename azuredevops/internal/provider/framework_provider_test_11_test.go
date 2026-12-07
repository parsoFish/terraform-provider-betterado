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

// TestFrameworkProvider_HasTest11Objects asserts the test suite entry order resource and
// the test settings list, sub result attachments, suite entries, suites and variables data
// sources are registered, and that the resource implements import.
func TestFrameworkProvider_HasTest11Objects(t *testing.T) {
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
	canImport, found := resources["betterado_test_suite_entry_order"]
	require.True(t, found, "betterado_test_suite_entry_order must be registered in Resources()")
	require.True(t, canImport, "betterado_test_suite_entry_order must implement ImportState")

	dataSources := map[string]bool{}
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		dataSources[meta.TypeName] = true
	}
	for _, name := range []string{
		"betterado_test_settings_list",
		"betterado_test_sub_result_attachments",
		"betterado_test_suite_entries",
		"betterado_test_suites",
		"betterado_test_variables",
	} {
		require.True(t, dataSources[name], "%s must be registered in DataSources()", name)
	}
}
