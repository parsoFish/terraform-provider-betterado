//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasMemberentitlement02DataSources asserts the service
// principal entitlement data source is registered.
func TestFrameworkProvider_HasMemberentitlement02DataSources(t *testing.T) {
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
	require.True(t, registered["betterado_service_principal_entitlement"],
		"betterado_service_principal_entitlement must be registered in DataSources()")
}
