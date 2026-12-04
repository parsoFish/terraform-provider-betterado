//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_RegistersFeed05 asserts that the resources and data
// sources of work package feed-05 are registered under their type names.
func TestFrameworkProvider_RegistersFeed05(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	resources := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var resp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		resources[resp.TypeName] = true
	}
	dataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var resp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		dataSources[resp.TypeName] = true
	}

	for _, name := range []string{
		"betterado_feed_view",
		"betterado_feed_global_permission",
		"betterado_feed_cargo_package_version_yank",
		"betterado_feed_package_upstreaming_behavior",
	} {
		assert.True(t, resources[name], "resource %s must be registered", name)
	}
	for _, name := range []string{
		"betterado_feed_view",
		"betterado_deleted_feeds",
		"betterado_feed_global_permissions",
		"betterado_feed_package_upstreaming_behavior",
	} {
		assert.True(t, dataSources[name], "data source %s must be registered", name)
	}
}
