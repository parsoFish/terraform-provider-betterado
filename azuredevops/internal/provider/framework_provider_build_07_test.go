//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasBuildListDataSources asserts that the build tag, build and
// source-webhook data sources are registered once each.
func TestFrameworkProvider_HasBuildListDataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	found := map[string]int{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		found[metaResp.TypeName]++
	}
	for _, name := range []string{"betterado_build_tags", "betterado_builds", "betterado_build_source_webhooks"} {
		require.Equal(t, 1, found[name], "%s must be registered exactly once", name)
	}
}
