//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasTestListDataSources asserts the test run, result,
// attachment and session list data sources are registered (test-10).
func TestFrameworkProvider_HasTestListDataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		require.False(t, registered[metaResp.TypeName], "%s is registered twice", metaResp.TypeName)
		registered[metaResp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_test_runs",
		"betterado_test_results",
		"betterado_test_run_attachments",
		"betterado_test_result_attachments",
		"betterado_test_run_log_attachments",
		"betterado_test_sessions",
	} {
		require.True(t, registered[name], "%s must be registered in DataSources()", name)
	}
}
