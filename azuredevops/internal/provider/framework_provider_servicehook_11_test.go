//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasServicehookSimulateMessagingAndZendeskResources
// asserts that the consumer action resources of servicehook-11 are registered.
func TestFrameworkProvider_HasServicehookSimulateMessagingAndZendeskResources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")

	registered := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registered[metaResp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_servicehook_vso_simulate_docker_push",
		"betterado_servicehook_vso_simulate_pull_request",
		"betterado_servicehook_workplace_messaging_apps_http_request",
		"betterado_servicehook_zapier_send_notification",
		"betterado_servicehook_zendesk_create_private_comment",
	} {
		require.True(t, registered[name], "framework provider must register the %s resource", name)
	}
}
