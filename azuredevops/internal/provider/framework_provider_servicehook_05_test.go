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

// TestFrameworkProvider_HasServicehookConsumerActionResourcesAndPublishersDataSource
// asserts that the typed consumer action resources and the publishers data
// source of servicehook-05 are registered.
func TestFrameworkProvider_HasServicehookConsumerActionResourcesAndPublishersDataSource(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	registeredResources := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registeredResources[metaResp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_servicehook_appveyor_trigger_build",
		"betterado_servicehook_azuqua_post_event_to_flo",
		"betterado_servicehook_azure_app_service_deploy_web_app",
		"betterado_servicehook_azure_service_bus_service_bus_notification_hub_send",
		"betterado_servicehook_azure_service_bus_service_bus_queue_send",
	} {
		require.True(t, registeredResources[name], "framework provider must register the %s resource", name)
	}

	registeredDataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registeredDataSources[metaResp.TypeName] = true
	}
	require.True(t, registeredDataSources["betterado_servicehook_publishers"], "framework provider must register the betterado_servicehook_publishers data source")
}
