//go:build all

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/stretchr/testify/require"

	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
)

// TestFrameworkProvider_Pipelines03DataSourcesRegistered asserts each pipelines-03 data source is
// registered exactly once.
func TestFrameworkProvider_Pipelines03DataSourcesRegistered(t *testing.T) {
	prov, ok := frameworkprovider.NewFrameworkProvider("test").(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	counts := map[string]int{}
	for _, factory := range prov.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		counts[meta.TypeName]++
	}
	for _, name := range []string{
		"betterado_pipeline_detected_build_frameworks",
		"betterado_pipeline_recommended_templates",
		"betterado_pipeline_repository_configurations",
		"betterado_pipeline_run_artifact",
		"betterado_pipeline_run_log",
		"betterado_pipeline_run_logs",
	} {
		require.Equal(t, 1, counts[name], "%s must be registered once in DataSources()", name)
	}
}
