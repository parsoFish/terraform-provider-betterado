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

// TestFrameworkProvider_Release06_HasReleaseOrganizationPipelineSettings asserts that the
// resource and the data source betterado_release_organization_pipeline_settings are registered.
func TestFrameworkProvider_Release06_HasReleaseOrganizationPipelineSettings(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")

	withResources, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	registeredResources := map[string]bool{}
	for _, factory := range withResources.Resources(context.Background()) {
		var meta resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		registeredResources[meta.TypeName] = true
	}
	require.True(t, registeredResources["betterado_release_organization_pipeline_settings"],
		"framework provider must register the betterado_release_organization_pipeline_settings resource")

	withDataSources, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")
	registeredDataSources := map[string]bool{}
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		registeredDataSources[meta.TypeName] = true
	}
	require.True(t, registeredDataSources["betterado_release_organization_pipeline_settings"],
		"framework provider must register the betterado_release_organization_pipeline_settings data source")
}
