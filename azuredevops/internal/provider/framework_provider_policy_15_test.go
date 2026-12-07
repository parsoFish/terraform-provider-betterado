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

// TestFrameworkProvider_HasPolicy15Types asserts the secrets scanning resources
// and the policy configuration data sources are registered.
func TestFrameworkProvider_HasPolicy15Types(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	resources := map[string]bool{}
	for _, factory := range withResources.Resources(context.Background()) {
		var meta resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		resources[meta.TypeName] = true
	}
	dataSources := map[string]bool{}
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		dataSources[meta.TypeName] = true
	}

	for _, name := range []string{
		"betterado_repository_policy_secrets_scanning",
		"betterado_repository_policy_secrets_scanning_alt",
	} {
		require.True(t, resources[name], "%s must be registered in Resources()", name)
		require.True(t, dataSources[name], "%s must be registered in DataSources()", name)
	}
	for _, name := range []string{
		"betterado_policy_configuration",
		"betterado_policy_configuration_revision",
		"betterado_policy_configuration_revisions",
	} {
		require.True(t, dataSources[name], "%s must be registered in DataSources()", name)
	}
}
