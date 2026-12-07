//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasAgentsDataSource asserts betterado_agents is registered.
func TestFrameworkProvider_HasAgentsDataSource(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	found := false
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		found = found || meta.TypeName == "betterado_agents"
	}
	require.True(t, found, "betterado_agents must be registered in DataSources()")
}
