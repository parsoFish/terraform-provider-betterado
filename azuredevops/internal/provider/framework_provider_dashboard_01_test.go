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

func TestFrameworkProvider_RegistersDashboardWidget(t *testing.T) {
	p, ok := frameworkprovider.NewFrameworkProvider("test").(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	foundResource := false
	for _, factory := range p.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		if metaResp.TypeName == "betterado_dashboard_widget" {
			foundResource = true
		}
	}
	require.True(t, foundResource, "framework provider must register the betterado_dashboard_widget resource")

	foundDataSource := false
	for _, factory := range p.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		if metaResp.TypeName == "betterado_dashboard_widget" {
			foundDataSource = true
		}
	}
	require.True(t, foundDataSource, "framework provider must register the betterado_dashboard_widget data source")
}
