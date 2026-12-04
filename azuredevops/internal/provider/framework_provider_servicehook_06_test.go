//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_RegistersServicehook06 asserts that the consumer data
// sources and the two consumer-specific subscription resources are registered.
func TestFrameworkProvider_RegistersServicehook06(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	resources := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var meta resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		resources[meta.TypeName] = true
	}
	dataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		dataSources[meta.TypeName] = true
	}

	for _, name := range []string{
		"betterado_servicehook_azure_service_bus_service_bus_topic_send",
		"betterado_servicehook_bamboo_queue_build",
	} {
		require.True(t, resources[name], "framework provider must register the %s resource", name)
	}

	for _, name := range []string{
		"betterado_servicehook_consumer",
		"betterado_servicehook_consumers",
		"betterado_servicehook_consumer_action",
		"betterado_servicehook_consumer_actions",
	} {
		require.True(t, dataSources[name], "framework provider must register the %s data source", name)
	}
}
