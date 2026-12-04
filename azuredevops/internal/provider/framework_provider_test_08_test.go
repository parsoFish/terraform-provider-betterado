//go:build all

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/stretchr/testify/require"

	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
)

// TestFrameworkProvider_RegistersTestPackage08 asserts that the resources and data
// sources of work package test-08 are registered under their documented names.
func TestFrameworkProvider_RegistersTestPackage08(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	resources := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		resources[metaResp.TypeName] = true
	}
	dataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		dataSources[metaResp.TypeName] = true
	}

	for _, name := range []string{"betterado_test_failure_type", "betterado_test_extension_field"} {
		require.True(t, resources[name], "framework provider must register the %s resource", name)
	}
	for _, name := range []string{
		"betterado_test_configurations",
		"betterado_test_case_suites",
		"betterado_test_cases",
		"betterado_test_suites_recycle_bin",
	} {
		require.True(t, dataSources[name], "framework provider must register the %s data source", name)
	}
}
