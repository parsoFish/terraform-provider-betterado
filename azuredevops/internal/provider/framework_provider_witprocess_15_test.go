//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasWitprocess15DataSources asserts the system controls
// and work item type behaviors data sources are registered.
func TestFrameworkProvider_HasWitprocess15DataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		require.False(t, registered[metaResp.TypeName], "%s is registered twice", metaResp.TypeName)
		registered[metaResp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_workitemtrackingprocess_system_controls",
		"betterado_workitemtrackingprocess_workitemtype_behaviors",
	} {
		require.True(t, registered[name], "%s must be registered in DataSources()", name)
	}
}
