//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_ChecksConfigurationDataSources asserts the three type-agnostic
// check configuration data sources are registered, once each (checks-016/017/018).
func TestFrameworkProvider_ChecksConfigurationDataSources(t *testing.T) {
	prov, ok := frameworkprovider.NewFrameworkProvider("test").(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]int{}
	for _, factory := range prov.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		registered[meta.TypeName]++
	}
	for _, name := range []string{
		"betterado_check_configuration",
		"betterado_check_configurations",
		"betterado_check_configurations_query",
	} {
		require.Equal(t, 1, registered[name], "%s must be registered exactly once", name)
	}
}
