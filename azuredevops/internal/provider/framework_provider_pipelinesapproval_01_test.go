//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_PipelinesApproval01_HasPipelineApprovalDataSource asserts that the
// singular betterado_pipeline_approval data source is registered next to the list data source.
func TestFrameworkProvider_PipelinesApproval01_HasPipelineApprovalDataSource(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registered[metaResp.TypeName] = true
	}
	require.True(t, registered["betterado_pipeline_approval"], "framework provider must register the betterado_pipeline_approval data source")
	require.True(t, registered["betterado_pipeline_approvals"], "framework provider must keep the betterado_pipeline_approvals data source")
}
