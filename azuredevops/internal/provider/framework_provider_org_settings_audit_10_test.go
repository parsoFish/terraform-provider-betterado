//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_OrgSettingsAudit10DataSources asserts the audit actions
// data source is registered exactly once (org-settings-audit-022).
func TestFrameworkProvider_OrgSettingsAudit10DataSources(t *testing.T) {
	prov, ok := frameworkprovider.NewFrameworkProvider("test").(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]int{}
	for _, factory := range prov.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		registered[meta.TypeName]++
	}
	for _, name := range []string{"betterado_audit_actions"} {
		require.Equal(t, 1, registered[name], "%s must be registered exactly once", name)
	}
}
