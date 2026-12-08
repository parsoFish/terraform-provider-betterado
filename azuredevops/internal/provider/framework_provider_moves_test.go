//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_RemovedTypesMoveToTheirReplacement holds that each type removed before 3.0.0
// can be carried to its replacement with a `moved` block: the replacement, as the provider serves it,
// accepts a state move.
func TestFrameworkProvider_RemovedTypesMoveToTheirReplacement(t *testing.T) {
	prov, ok := frameworkprovider.NewFrameworkProvider("test").(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")

	served := map[string]resource.Resource{}
	for _, factory := range prov.Resources(context.Background()) {
		r := factory()
		var meta resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		served[meta.TypeName] = r
	}

	for replacement, removed := range map[string]string{
		"betterado_extension":                   "betterado_extension_install",
		"betterado_pipeline_authorization":      "betterado_resource_authorization",
		"betterado_serviceendpoint_runpipeline": "betterado_serviceendpoint_azuredevops",
	} {
		r, ok := served[replacement]
		require.True(t, ok, "%s must be registered", replacement)
		movable, ok := r.(resource.ResourceWithMoveState)
		require.True(t, ok, "%s must accept the state of %s with a moved block", replacement, removed)
		require.NotEmpty(t, movable.MoveState(context.Background()), "%s must have a state mover for %s", replacement, removed)
	}
}
