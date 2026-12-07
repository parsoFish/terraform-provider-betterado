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

// TestFrameworkProvider_HasTaskAgent24Objects asserts the task group permissions and variable group
// project share resources and the secure files, task definitions, task group revisions and variable
// groups data sources are registered, and that the resources implement import.
func TestFrameworkProvider_HasTaskAgent24Objects(t *testing.T) {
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
		r := factory()
		var meta resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		_, canImport := r.(resource.ResourceWithImportState)
		resources[meta.TypeName] = canImport
	}
	for _, name := range []string{"betterado_task_group_permissions", "betterado_variable_group_project_share"} {
		canImport, found := resources[name]
		require.True(t, found, "%s must be registered in Resources()", name)
		require.True(t, canImport, "%s must implement ImportState", name)
	}

	dataSources := map[string]bool{}
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		dataSources[meta.TypeName] = true
	}
	for _, name := range []string{"betterado_secure_files", "betterado_task_definitions", "betterado_task_group_revisions", "betterado_variable_groups"} {
		require.True(t, dataSources[name], "%s must be registered in DataSources()", name)
	}
}
