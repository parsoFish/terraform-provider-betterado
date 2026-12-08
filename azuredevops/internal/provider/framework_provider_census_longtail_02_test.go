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

// TestFrameworkProvider_HasCensusLongtail02Registrations asserts the location
// service definition, TFVC and reporting resources and data sources are
// registered once each.
func TestFrameworkProvider_HasCensusLongtail02Registrations(t *testing.T) {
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
	dataSources := map[string]int{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		dataSources[metaResp.TypeName]++
	}

	for _, name := range []string{
		"betterado_location_service_definition",
		"betterado_tfvc_branch",
		"betterado_reporting_chart_configuration",
	} {
		require.Equal(t, 1, resources[name], "%s must be registered exactly once in Resources()", name)
	}
	for _, name := range []string{
		"betterado_location_service_definition",
		"betterado_location_service_definitions",
		"betterado_tfvc_branches",
		"betterado_tfvc_changeset",
	} {
		require.Equal(t, 1, dataSources[name], "%s must be registered exactly once in DataSources()", name)
	}
}
