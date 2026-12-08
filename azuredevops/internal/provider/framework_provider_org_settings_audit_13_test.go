//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasOAuthWhitelistEntryResource asserts the OAuth
// whitelist entry resource is held back (org-settings-audit-150).
func TestFrameworkProvider_HasOAuthWhitelistEntryResource(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")

	registered := map[string]int{}
	for _, factory := range withResources.Resources(context.Background()) {
		var meta resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		registered[meta.TypeName]++
	}
	require.Zero(t, registered["betterado_oauth_whitelist_entry"], "betterado_oauth_whitelist_entry is held back and must not be registered in Resources()")
}
