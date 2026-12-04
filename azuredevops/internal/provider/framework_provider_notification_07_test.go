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

// TestFrameworkProvider_HasNotification07Registrations asserts the resources and
// data sources of work package notification-07 are registered.
func TestFrameworkProvider_HasNotification07Registrations(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	resources := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		resources[metaResp.TypeName] = true
	}
	dataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		dataSources[metaResp.TypeName] = true
	}

	for _, name := range []string{
		"betterado_notification_subscription_user_settings",
		"betterado_notification_settings",
	} {
		require.True(t, resources[name], "resource %s must be registered", name)
	}
	for _, name := range []string{
		"betterado_notification_subscription_user_settings",
		"betterado_notification_settings",
		"betterado_notification_event_types",
	} {
		require.True(t, dataSources[name], "data source %s must be registered", name)
	}
}
