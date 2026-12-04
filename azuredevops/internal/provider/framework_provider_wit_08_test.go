//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasWorkItemCatalogDataSources asserts the work item
// icon, recycle bin, relation type, tag, template and project work item type
// data sources are registered once each.
func TestFrameworkProvider_HasWorkItemCatalogDataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]int{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registered[metaResp.TypeName]++
	}
	for _, name := range []string{
		"betterado_workitem_icons",
		"betterado_workitem_recyclebin",
		"betterado_workitem_relation_types",
		"betterado_workitem_tags",
		"betterado_workitem_templates",
		"betterado_workitem_type",
	} {
		require.Equal(t, 1, registered[name], "%s must be registered exactly once in DataSources()", name)
	}
}
