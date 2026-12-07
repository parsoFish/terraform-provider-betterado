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

// TestFrameworkProvider_MemberEntitlement03Registration asserts the user
// entitlement resource still implements import and that the user entitlement
// data source is registered.
func TestFrameworkProvider_MemberEntitlement03Registration(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	canImport, found := false, false
	for _, factory := range withResources.Resources(context.Background()) {
		r := factory()
		var meta resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		if meta.TypeName == "betterado_user_entitlement" {
			found = true
			_, canImport = r.(resource.ResourceWithImportState)
		}
	}
	require.True(t, found, "betterado_user_entitlement must be registered in Resources()")
	require.True(t, canImport, "betterado_user_entitlement must implement ImportState")

	registered := false
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		if meta.TypeName == "betterado_user_entitlement" {
			registered = true
		}
	}
	require.True(t, registered, "betterado_user_entitlement must be registered in DataSources()")
}
