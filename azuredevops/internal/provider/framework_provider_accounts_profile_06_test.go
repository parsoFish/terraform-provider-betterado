//go:build all

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasProfileAvatar asserts the profile avatar resource and
// data source are registered (accounts-profile-077, accounts-profile-078).
func TestFrameworkProvider_HasProfileAvatar(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")

	rp, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	resources := map[string]bool{}
	for _, factory := range rp.Resources(context.Background()) {
		var resp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		require.False(t, resources[resp.TypeName], "%s is registered twice", resp.TypeName)
		resources[resp.TypeName] = true
	}
	require.True(t, resources["betterado_profile_avatar"], "betterado_profile_avatar must be registered in Resources()")

	dp, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")
	dataSources := map[string]bool{}
	for _, factory := range dp.DataSources(context.Background()) {
		var resp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		require.False(t, dataSources[resp.TypeName], "%s is registered twice", resp.TypeName)
		dataSources[resp.TypeName] = true
	}
	require.True(t, dataSources["betterado_profile_avatar"], "betterado_profile_avatar must be registered in DataSources()")
}
