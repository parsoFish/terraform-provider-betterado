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

// TestFrameworkProvider_HasBuild03ResourcesAndDataSources asserts the build artifacts, changes,
// definition template, retention lease and retention settings objects are registered.
func TestFrameworkProvider_HasBuild03ResourcesAndDataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	registeredResources := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var resp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		registeredResources[resp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_build_definition_template",
		"betterado_build_retention_lease",
		"betterado_build_retention_settings",
	} {
		require.True(t, registeredResources[name], "%s must be registered in Resources()", name)
	}

	registeredDataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var resp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		registeredDataSources[resp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_build_artifacts",
		"betterado_build_changes",
		"betterado_build_definition_template",
		"betterado_build_retention_lease",
		"betterado_build_retention_settings",
	} {
		require.True(t, registeredDataSources[name], "%s must be registered in DataSources()", name)
	}
}
