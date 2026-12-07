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

// TestFrameworkProvider_HasServiceEndpoint28Types asserts that the Chef, Docker
// Host, GitHub Enterprise Cloud, OAuth configuration and OCI for Terraform
// service endpoint resources and data sources are registered, and that every
// resource implements import.
func TestFrameworkProvider_HasServiceEndpoint28Types(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	typeNames := []string{
		"betterado_serviceendpoint_chef",
		"betterado_serviceendpoint_dockerhost",
		"betterado_serviceendpoint_github_enterprise_cloud",
		"betterado_serviceendpoint_oauth_configuration",
		"betterado_serviceendpoint_oci_terraform",
	}

	registeredResources := map[string]resource.Resource{}
	for _, factory := range withResources.Resources(context.Background()) {
		r := factory()
		var meta resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		registeredResources[meta.TypeName] = r
	}
	registeredDataSources := map[string]bool{}
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		registeredDataSources[meta.TypeName] = true
	}

	for _, typeName := range typeNames {
		r, found := registeredResources[typeName]
		require.True(t, found, "%s must be registered in Resources()", typeName)
		_, canImport := r.(resource.ResourceWithImportState)
		require.True(t, canImport, "%s must implement ImportState", typeName)
		require.True(t, registeredDataSources[typeName], "%s must be registered in DataSources()", typeName)
	}
}
