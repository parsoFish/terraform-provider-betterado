//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/stretchr/testify/require"

	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
)

// TestFrameworkProvider_HasReleaseTrackingDataSources asserts the six release data sources of
// release-09 are each registered exactly once in DataSources().
func TestFrameworkProvider_HasReleaseTrackingDataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	counts := map[string]int{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		counts[metaResp.TypeName]++
	}
	for _, name := range []string{
		"betterado_release_definition_source_branches",
		"betterado_release_definition_tags",
		"betterado_release_deployment_resource",
		"betterado_release_deployments",
		"betterado_release_environment",
		"betterado_release_environment_tasks",
	} {
		require.Equal(t, 1, counts[name], "%s must be registered once in DataSources()", name)
	}
}
