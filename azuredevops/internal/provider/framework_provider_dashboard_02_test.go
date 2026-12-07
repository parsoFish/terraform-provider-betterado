//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasDashboardWidgetTypesDataSource asserts
// betterado_dashboard_widget_types is registered in DataSources().
func TestFrameworkProvider_HasDashboardWidgetTypesDataSource(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	const typeName = "betterado_dashboard_widget_types"
	found := false
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		found = found || meta.TypeName == typeName
	}
	require.True(t, found, "%s must be registered in DataSources()", typeName)
}
