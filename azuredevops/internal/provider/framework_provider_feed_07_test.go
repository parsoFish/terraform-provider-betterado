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

// TestFrameworkProvider_HasFeedPackageStateResourcesAndDataSources asserts that
// the package version state resources and the package data sources are registered.
func TestFrameworkProvider_HasFeedPackageStateResourcesAndDataSources(t *testing.T) {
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
	for _, name := range []string{
		"betterado_feed_package_version_deprecation",
		"betterado_feed_package_version_listing",
	} {
		require.True(t, resources[name], "framework provider must register the %s resource", name)
	}

	dataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		dataSources[metaResp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_feed_packages",
		"betterado_feed_package_version",
		"betterado_feed_package_versions",
		"betterado_feed_package_version_provenance",
	} {
		require.True(t, dataSources[name], "framework provider must register the %s data source", name)
	}
}
