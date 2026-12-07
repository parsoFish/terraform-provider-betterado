//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasPipelineListDataSources asserts the pipeline and
// pipeline-run list data sources are registered exactly once (pipelines-023,
// pipelines-041).
func TestFrameworkProvider_HasPipelineListDataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]int{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registered[metaResp.TypeName]++
	}
	for _, name := range []string{"betterado_pipelines", "betterado_pipeline_runs"} {
		require.Equal(t, 1, registered[name], "%s must be registered once in DataSources()", name)
	}
}
