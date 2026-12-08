//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasOrgSettingsAudit14DataSources asserts the
// organisation settings read data sources are registered, each once
// (org-settings-audit-009, -079, -131, -142, -149); the Entra app info and
// tenant policy information data sources are held back.
func TestFrameworkProvider_HasOrgSettingsAudit14DataSources(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]int{}
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		registered[meta.TypeName]++
	}
	for _, typeName := range []string{
		"betterado_audit_streams",
		"betterado_oauth_app_registrations",
		"betterado_organization_policy_information",
	} {
		require.Equal(t, 1, registered[typeName], "%s must be registered once in DataSources()", typeName)
	}
	for _, typeName := range []string{"betterado_entra_app_info", "betterado_tenant_policy_information"} {
		require.Zero(t, registered[typeName], "%s is held back and must not be registered in DataSources()", typeName)
	}
}
