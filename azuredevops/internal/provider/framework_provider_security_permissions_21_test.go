//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_SecurityPermissions21Registered asserts betterado_tfvc_permissions
// is registered exactly once (security-permissions-212).
func TestFrameworkProvider_SecurityPermissions21Registered(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")

	res, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	seen := map[string]int{}
	for _, factory := range res.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		seen[metaResp.TypeName]++
	}
	require.Equal(t, 1, seen["betterado_tfvc_permissions"], "betterado_tfvc_permissions must be registered exactly once")
}
