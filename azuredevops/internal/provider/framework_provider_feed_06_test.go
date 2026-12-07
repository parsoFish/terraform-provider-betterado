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

// TestFrameworkProvider_HasFeed06PackageObjects asserts the feed id list, the
// package lookup, the protocol-specific package version data sources and the
// npm dist-tag resource are registered.
func TestFrameworkProvider_HasFeed06PackageObjects(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement DataSources() and Resources()")

	dataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		require.False(t, dataSources[metaResp.TypeName], "%s is registered twice", metaResp.TypeName)
		dataSources[metaResp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_feed_ids",
		"betterado_feed_package",
		"betterado_feed_maven_package_version",
		"betterado_feed_npm_package_version",
		"betterado_feed_nuget_package_version",
	} {
		require.True(t, dataSources[name], "%s must be registered in DataSources()", name)
	}

	resources := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		require.False(t, resources[metaResp.TypeName], "%s is registered twice", metaResp.TypeName)
		resources[metaResp.TypeName] = true
	}
	require.True(t, resources["betterado_feed_npm_package_dist_tag"], "betterado_feed_npm_package_dist_tag must be registered in Resources()")
}
