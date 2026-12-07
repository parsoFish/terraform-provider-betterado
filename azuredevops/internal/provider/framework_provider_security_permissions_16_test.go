//go:build all

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/stretchr/testify/require"

	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
)

// TestFrameworkProvider_SecurityPermissions16_WorkItemQueryPermissions asserts that
// betterado_workitemquery_permissions is registered as a resource and as a data source.
func TestFrameworkProvider_SecurityPermissions16_WorkItemQueryPermissions(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	resourceFound := false
	for _, factory := range prov.Resources(context.Background()) {
		var meta resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		if meta.TypeName == "betterado_workitemquery_permissions" {
			resourceFound = true
		}
	}
	require.True(t, resourceFound, "betterado_workitemquery_permissions must be registered in Resources()")

	dataSourceFound := false
	for _, factory := range prov.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		if meta.TypeName == "betterado_workitemquery_permissions" {
			dataSourceFound = true
		}
	}
	require.True(t, dataSourceFound, "betterado_workitemquery_permissions must be registered in DataSources()")
}
