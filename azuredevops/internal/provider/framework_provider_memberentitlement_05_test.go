//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasMemberEntitlement05DataSources asserts the licensing,
// commerce and group entitlement member data sources are registered.
func TestFrameworkProvider_HasMemberEntitlement05DataSources(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]bool{}
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		registered[meta.TypeName] = true
	}
	for _, typeName := range []string{
		"betterado_licensing_account_entitlement",
		"betterado_licensing_account_entitlements",
		"betterado_commerce_package",
		"betterado_commerce_offer_meters",
		"betterado_group_entitlement_members",
	} {
		require.True(t, registered[typeName], "%s must be registered in DataSources()", typeName)
	}
	require.False(t, registered["betterado_commerce_offer_subscription"], "betterado_commerce_offer_subscription is held back and must not be registered in DataSources()")
}
