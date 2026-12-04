//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasGcpTerraformAndGenericGitDataSources asserts the
// gcp_terraform and generic_git service endpoint data sources are registered once.
func TestFrameworkProvider_HasGcpTerraformAndGenericGitDataSources(t *testing.T) {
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
	for _, name := range []string{
		"betterado_serviceendpoint_gcp_terraform",
		"betterado_serviceendpoint_generic_git",
	} {
		require.Equal(t, 1, registered[name], "%s must be registered exactly once in DataSources()", name)
	}
}
