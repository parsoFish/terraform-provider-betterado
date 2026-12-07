//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasDashboardListDataSources asserts the dashboards,
// dashboard widgets and dashboard widget type data sources are registered.
func TestFrameworkProvider_HasDashboardListDataSources(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]bool{}
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		registered[meta.TypeName] = true
	}
	for _, typeName := range []string{
		"betterado_dashboards",
		"betterado_dashboard_widgets",
		"betterado_dashboard_widget_type",
	} {
		require.True(t, registered[typeName], "%s must be registered in DataSources()", typeName)
	}
}
