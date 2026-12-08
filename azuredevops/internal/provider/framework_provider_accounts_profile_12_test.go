//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasAccountsProfile12DataSources asserts the resource
// area data source is registered and that betterado_service_definitions, which
// duplicated betterado_location_service_definitions, is removed.
func TestFrameworkProvider_HasAccountsProfile12DataSources(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]bool{}
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		registered[meta.TypeName] = true
	}
	require.True(t, registered["betterado_resource_area"], "betterado_resource_area must be registered in DataSources()")
	require.True(t, registered["betterado_location_service_definitions"], "betterado_location_service_definitions must be registered in DataSources()")
	require.False(t, registered["betterado_service_definitions"], "betterado_service_definitions is removed (use betterado_location_service_definitions)")
}
