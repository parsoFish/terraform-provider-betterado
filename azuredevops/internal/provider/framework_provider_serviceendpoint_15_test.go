//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasAzureServiceBusDataSource asserts the Azure Service
// Bus service endpoint data source is registered.
func TestFrameworkProvider_HasAzureServiceBusDataSource(t *testing.T) {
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
	require.True(t, registered["betterado_serviceendpoint_azure_service_bus"],
		"betterado_serviceendpoint_azure_service_bus must be registered in DataSources()")
}
