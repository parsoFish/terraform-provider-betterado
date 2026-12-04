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

// TestFrameworkProvider_CensusLongtail01Registered asserts the Advanced Security
// enablement resources and data sources, the file container data sources and the
// token revocation rules data source are registered exactly once
// (census-longtail-001..008, 119, org-settings-audit-040).
func TestFrameworkProvider_CensusLongtail01Registered(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")

	res, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	resources := map[string]bool{}
	for _, factory := range res.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		require.False(t, resources[metaResp.TypeName], "%s is registered twice", metaResp.TypeName)
		resources[metaResp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_advanced_security_organization_enablement",
		"betterado_advanced_security_project_enablement",
		"betterado_advanced_security_repository_enablement",
	} {
		require.True(t, resources[name], "%s must be registered in Resources()", name)
	}

	ds, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")
	dataSources := map[string]bool{}
	for _, factory := range ds.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		require.False(t, dataSources[metaResp.TypeName], "%s is registered twice", metaResp.TypeName)
		dataSources[metaResp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_advanced_security_organization_enablement",
		"betterado_advanced_security_project_enablement",
		"betterado_advanced_security_repository_enablement",
		"betterado_file_containers",
		"betterado_file_container_items",
		"betterado_token_revocation_rules",
	} {
		require.True(t, dataSources[name], "%s must be registered in DataSources()", name)
	}
}
