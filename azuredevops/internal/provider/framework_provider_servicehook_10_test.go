//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasServicehookTrelloUservoiceAndVsoSimulateResources
// asserts that the Trello createList, UserVoice and vso simulate consumer action
// resources of servicehook-10 are registered.
func TestFrameworkProvider_HasServicehookTrelloUservoiceAndVsoSimulateResources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")

	registeredResources := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registeredResources[metaResp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_servicehook_trello_create_list",
		"betterado_servicehook_uservoice_send_linked_work_item_event",
		"betterado_servicehook_vso_simulate_acr_push",
		"betterado_servicehook_vso_simulate_build_completion",
		"betterado_servicehook_vso_simulate_code_push",
		"betterado_servicehook_vso_simulate_comment",
	} {
		require.True(t, registeredResources[name], "framework provider must register the %s resource", name)
	}
}
