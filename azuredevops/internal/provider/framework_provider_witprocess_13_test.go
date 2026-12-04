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

// TestFrameworkProvider_HasWitProcess13 asserts the resource and the data sources added for the
// state, layout, fields and inherited work item type objects are registered exactly once.
func TestFrameworkProvider_HasWitProcess13(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	resources := map[string]int{}
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		resources[metaResp.TypeName]++
	}
	require.Equal(t, 1, resources["betterado_workitemtrackingprocess_inherited_workitemtype"],
		"betterado_workitemtrackingprocess_inherited_workitemtype must be registered once in Resources()")

	dataSources := map[string]int{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		dataSources[metaResp.TypeName]++
	}
	for _, name := range []string{
		"betterado_workitemtrackingprocess_state",
		"betterado_workitemtrackingprocess_layout",
		"betterado_workitemtrackingprocess_fields",
	} {
		require.Equal(t, 1, dataSources[name], "%s must be registered once in DataSources()", name)
	}
}
