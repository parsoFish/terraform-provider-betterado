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

// TestFrameworkProvider_HasWorkItemTrackingProcessBehavior asserts the process
// behavior resource (with import) and data source are registered once each.
func TestFrameworkProvider_HasWorkItemTrackingProcessBehavior(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	const typeName = "betterado_workitemtrackingprocess_behavior"

	resources := 0
	for _, factory := range withResources.Resources(context.Background()) {
		r := factory()
		var meta resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		if meta.TypeName != typeName {
			continue
		}
		resources++
		_, canImport := r.(resource.ResourceWithImportState)
		require.True(t, canImport, "%s must implement ImportState", typeName)
	}
	require.Equal(t, 1, resources, "%s must be registered once in Resources()", typeName)

	dataSources := 0
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		if meta.TypeName == typeName {
			dataSources++
		}
	}
	require.Equal(t, 1, dataSources, "%s must be registered once in DataSources()", typeName)
}
