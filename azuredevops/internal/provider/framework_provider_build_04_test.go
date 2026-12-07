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

// TestFrameworkProvider_HasBuild04ResourcesAndDataSources asserts the build settings resource and
// the build, settings, timeline, work items, attachments and definition revisions data sources are registered.
func TestFrameworkProvider_HasBuild04ResourcesAndDataSources(t *testing.T) {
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
	require.True(t, registeredResources["betterado_build_settings"], "betterado_build_settings must be registered in Resources()")

	registeredDataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var resp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		registeredDataSources[resp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_build",
		"betterado_build_settings",
		"betterado_build_timeline",
		"betterado_build_work_items",
		"betterado_build_attachments",
		"betterado_build_definition_revisions",
	} {
		require.True(t, registeredDataSources[name], "%s must be registered in DataSources()", name)
	}
}
