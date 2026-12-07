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

// TestFrameworkProvider_SecurityPermissions20Registered asserts the typed
// environment, agent pool and task group permission resources, the ACL
// resource, and the single-entry and permissions report data sources are
// registered exactly once.
func TestFrameworkProvider_SecurityPermissions20Registered(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")

	res, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	resources := map[string]int{}
	for _, factory := range res.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		resources[metaResp.TypeName]++
	}
	for _, name := range []string{
		"betterado_environment_permissions",
		"betterado_agent_pool_permissions",
		"betterado_taskgroup_permissions",
		"betterado_security_acl",
	} {
		require.Equal(t, 1, resources[name], "%s must be registered exactly once in Resources()", name)
	}

	ds, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")
	dataSources := map[string]int{}
	for _, factory := range ds.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		dataSources[metaResp.TypeName]++
	}
	for _, name := range []string{
		"betterado_security_permission",
		"betterado_permissions_reports",
	} {
		require.Equal(t, 1, dataSources[name], "%s must be registered exactly once in DataSources()", name)
	}
}
