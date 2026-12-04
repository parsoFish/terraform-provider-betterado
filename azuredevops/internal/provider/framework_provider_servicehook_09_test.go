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

// TestFrameworkProvider_HasServicehook09ResourcesAndDataSources asserts that the
// Slack, Office 365, Teams and Trello action resources and the publisher and
// subscriptions data sources are registered.
func TestFrameworkProvider_HasServicehook09ResourcesAndDataSources(t *testing.T) {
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
		"betterado_servicehook_office365_post_message_to_group",
		"betterado_servicehook_slack_post_message_to_channel",
		"betterado_servicehook_teams_post_message_to_team",
		"betterado_servicehook_trello_create_card",
	} {
		require.True(t, registeredResources[name], "framework provider must register the %s resource", name)
	}

	registeredDataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registeredDataSources[metaResp.TypeName] = true
	}
	for _, name := range []string{"betterado_servicehook_publisher", "betterado_servicehook_subscriptions"} {
		require.True(t, registeredDataSources[name], "framework provider must register the %s data source", name)
	}
}
