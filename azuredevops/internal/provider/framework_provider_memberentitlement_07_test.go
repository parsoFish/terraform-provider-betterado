//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasMemberEntitlement07Objects asserts the entitlement
// search, users summary and licensing extension data sources are registered.
func TestFrameworkProvider_HasMemberEntitlement07Objects(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok)

	dataSources := map[string]bool{}
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		dataSources[meta.TypeName] = true
	}
	for _, name := range []string{
		"betterado_user_entitlements",
		"betterado_member_entitlements",
		"betterado_users_summary",
		"betterado_licensing_extension_status",
		"betterado_licensing_user_extension_entitlements",
	} {
		require.True(t, dataSources[name], "%s must be registered in DataSources()", name)
	}
}
