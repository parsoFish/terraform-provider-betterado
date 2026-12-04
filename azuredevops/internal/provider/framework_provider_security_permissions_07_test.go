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

// TestFrameworkProvider_SecurityPermissions07_ProcessPermissions asserts that
// betterado_workitemtrackingprocess_process_permissions is registered as a resource and as a data source.
func TestFrameworkProvider_SecurityPermissions07_ProcessPermissions(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	const typeName = "betterado_workitemtrackingprocess_process_permissions"

	resourceFound := false
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		if metaResp.TypeName == typeName {
			resourceFound = true
		}
	}
	require.True(t, resourceFound, "framework provider must register the %s resource", typeName)

	dataSourceFound := false
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		if metaResp.TypeName == typeName {
			dataSourceFound = true
		}
	}
	require.True(t, dataSourceFound, "framework provider must register the %s data source", typeName)
}
