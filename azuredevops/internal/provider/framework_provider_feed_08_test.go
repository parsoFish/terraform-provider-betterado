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

// TestFrameworkProvider_HasFeedPermissionsPyPiAndRecycleBinDataSources asserts
// that the feed permissions, PyPI package version and recycle bin data sources
// are registered, each under a unique name.
func TestFrameworkProvider_HasFeedPermissionsPyPiAndRecycleBinDataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	registered := map[string]int{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registered[metaResp.TypeName]++
	}
	for _, name := range []string{
		"betterado_feed_permissions",
		"betterado_feed_pypi_package_version",
		"betterado_feed_recycle_bin_package",
		"betterado_feed_recycle_bin_package_version",
		"betterado_feed_recycle_bin_package_versions",
	} {
		require.Equal(t, 1, registered[name], "framework provider must register the %s data source exactly once", name)
	}
}
