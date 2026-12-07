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

// TestFrameworkProvider_MemberEntitlement01Registration asserts the group
// entitlement resource and data source are each registered exactly once.
func TestFrameworkProvider_MemberEntitlement01Registration(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")

	resources, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	resourceCount := 0
	for _, factory := range resources.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		if metaResp.TypeName == "betterado_group_entitlement" {
			resourceCount++
		}
	}
	require.Equal(t, 1, resourceCount, "betterado_group_entitlement resource must be registered once")

	dataSources, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")
	dataSourceCount := 0
	for _, factory := range dataSources.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		if metaResp.TypeName == "betterado_group_entitlement" {
			dataSourceCount++
		}
	}
	require.Equal(t, 1, dataSourceCount, "betterado_group_entitlement data source must be registered once")
}
