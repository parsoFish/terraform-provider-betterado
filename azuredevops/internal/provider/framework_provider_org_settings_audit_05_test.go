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

// TestFrameworkProvider_HasOrgSettingsAudit05Resources asserts that the organization policy resource is held back.
func TestFrameworkProvider_HasOrgSettingsAudit05Resources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")

	registered := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registered[metaResp.TypeName] = true
	}
	for _, name := range []string{"betterado_organization_policy"} {
		require.False(t, registered[name], "%s is held back and must not be registered as a resource", name)
	}
}

// TestFrameworkProvider_HasOrgSettingsAudit05DataSources asserts that the organization policy data source is registered.
func TestFrameworkProvider_HasOrgSettingsAudit05DataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registered[metaResp.TypeName] = true
	}
	for _, name := range []string{"betterado_organization_policy"} {
		require.True(t, registered[name], "framework provider must register the %s data source", name)
	}
}
