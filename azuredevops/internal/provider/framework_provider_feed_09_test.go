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

// TestFrameworkProvider_RegistersFeed09 asserts that the data sources of work
// package feed-09 are registered under their type names.
func TestFrameworkProvider_RegistersFeed09(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	dataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var resp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		dataSources[resp.TypeName] = true
	}

	for _, name := range []string{
		"betterado_feeds",
		"betterado_feed_views",
		"betterado_feed_recycle_bin_packages",
		"betterado_feed_universal_package_metadata",
		"betterado_feed_universal_package_version",
	} {
		assert.True(t, dataSources[name], "data source %s must be registered", name)
	}
}
