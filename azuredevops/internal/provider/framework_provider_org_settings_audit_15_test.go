//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasOrgSettingsAudit15DataSources asserts that the
// OAuth whitelist, organization policies and settings entries data sources are
// registered.
func TestFrameworkProvider_HasOrgSettingsAudit15DataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")

	dsProv, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]bool{}
	for _, factory := range dsProv.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registered[metaResp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_oauth_whitelist_entries",
		"betterado_organization_policies",
		"betterado_settings_entries",
	} {
		require.True(t, registered[name], "framework provider must register the %s data source", name)
	}
}
