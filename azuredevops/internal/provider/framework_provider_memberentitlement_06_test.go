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

// TestFrameworkProvider_HasMemberentitlement06LicensingDataSources asserts that
// the licensing and group entitlement data sources of memberentitlement-06 are
// registered.
func TestFrameworkProvider_HasMemberentitlement06LicensingDataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	registered := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registered[metaResp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_group_entitlements",
		"betterado_group_licensing_rule",
		"betterado_group_licensing_rules",
		"betterado_licensing_account_assigned_extensions",
		"betterado_licensing_account_usage",
	} {
		require.True(t, registered[name], "framework provider must register the %s data source", name)
	}
}

// TestFrameworkProvider_HasMemberentitlement06ExtensionAssignmentResource asserts that the
// licensing extension assignment resource is registered.
func TestFrameworkProvider_HasMemberentitlement06ExtensionAssignmentResource(t *testing.T) {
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
	require.True(t, registered["betterado_licensing_extension_assignment"], "framework provider must register the betterado_licensing_extension_assignment resource")
}
