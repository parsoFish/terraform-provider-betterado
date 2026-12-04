//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasServicehookMobileCenterAndMygetResources
// asserts that the App Center and MyGet consumer action resources of
// servicehook-08 are registered.
func TestFrameworkProvider_HasServicehookMobileCenterAndMygetResources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	registeredResources := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registeredResources[metaResp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_servicehook_mobile_center_send_notification",
		"betterado_servicehook_myget_publish_package",
		"betterado_servicehook_myget_trigger_build",
	} {
		require.True(t, registeredResources[name], "framework provider must register the %s resource", name)
	}
}
