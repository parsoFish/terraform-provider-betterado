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

// TestFrameworkProvider_HasServicehookMonitoringConsumerActionsAndEventTypeDataSources
// asserts that the Datadog, Grafana and Jenkins consumer action resources and
// the event type data sources of servicehook-07 are registered.
func TestFrameworkProvider_HasServicehookMonitoringConsumerActionsAndEventTypeDataSources(t *testing.T) {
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
		"betterado_servicehook_datadog_post_event_in_datadog",
		"betterado_servicehook_grafana_add_annotation",
		"betterado_servicehook_jenkins_trigger_generic_build",
		"betterado_servicehook_jenkins_trigger_git_build",
	} {
		require.True(t, registeredResources[name], "framework provider must register the %s resource", name)
	}

	registeredDataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registeredDataSources[metaResp.TypeName] = true
	}
	for _, name := range []string{"betterado_servicehook_event_type", "betterado_servicehook_event_types"} {
		require.True(t, registeredDataSources[name], "framework provider must register the %s data source", name)
	}
}
