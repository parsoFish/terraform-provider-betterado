//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasOrgSettingsAudit06OAuthHostAuthorization asserts the
// OAuth host authorization data source is registered and the resource is held back.
func TestFrameworkProvider_HasOrgSettingsAudit06OAuthHostAuthorization(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	resources := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		require.False(t, resources[metaResp.TypeName], "%s is registered twice", metaResp.TypeName)
		resources[metaResp.TypeName] = true
	}
	require.False(t, resources["betterado_oauth_host_authorization"], "betterado_oauth_host_authorization is held back and must not be registered in Resources()")

	dataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		require.False(t, dataSources[metaResp.TypeName], "%s is registered twice", metaResp.TypeName)
		dataSources[metaResp.TypeName] = true
	}
	require.True(t, dataSources["betterado_oauth_host_authorization"], "betterado_oauth_host_authorization must be registered in DataSources()")
}
