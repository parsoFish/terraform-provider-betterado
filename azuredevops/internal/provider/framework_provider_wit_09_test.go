//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasProjectWorkItemTypeDataSources asserts the project
// level work item type data sources are registered once each.
func TestFrameworkProvider_HasProjectWorkItemTypeDataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		require.False(t, registered[metaResp.TypeName], "%s is registered twice", metaResp.TypeName)
		registered[metaResp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_workitem_types",
		"betterado_workitem_type_categories",
		"betterado_workitem_type_category",
		"betterado_workitem_type_states",
		"betterado_workitem_type_fields",
		"betterado_workitem_type_colors_icons",
	} {
		require.True(t, registered[name], "%s must be registered in DataSources()", name)
	}
}
