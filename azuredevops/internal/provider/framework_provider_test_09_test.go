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

// TestFrameworkProvider_HasTest09DataSources asserts the test plan list, recycle bin,
// test point and test lookup data sources are registered.
func TestFrameworkProvider_HasTest09DataSources(t *testing.T) {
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
	for _, name := range []string{
		"betterado_test_plans",
		"betterado_test_plans_recycle_bin",
		"betterado_test_points",
		"betterado_test_failure_types",
		"betterado_test_resolution_states",
	} {
		require.True(t, registered[name], "%s must be registered in DataSources()", name)
	}
}

// TestFrameworkProvider_HasTestPointTesterResource asserts the test point tester
// resource is registered.
func TestFrameworkProvider_HasTestPointTesterResource(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")

	registered := map[string]bool{}
	for _, factory := range withResources.Resources(context.Background()) {
		var meta resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		registered[meta.TypeName] = true
	}
	require.True(t, registered["betterado_test_point_tester"], "betterado_test_point_tester must be registered in Resources()")
}
