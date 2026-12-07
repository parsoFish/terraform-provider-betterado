//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/stretchr/testify/require"

	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
)

// TestFrameworkProvider_HasReleaseWave4Seven asserts the release folder permissions resource and the
// release, release folders, agent artifacts and approval history data sources are each registered
// exactly once (release-07).
func TestFrameworkProvider_HasReleaseWave4Seven(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	resourceCount := map[string]int{}
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		resourceCount[metaResp.TypeName]++
	}
	dataSourceCount := map[string]int{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		dataSourceCount[metaResp.TypeName]++
	}

	require.Equal(t, 1, resourceCount["betterado_release_folder_permissions"], "betterado_release_folder_permissions must be registered once in Resources()")
	for _, name := range []string{
		"betterado_release",
		"betterado_release_folders",
		"betterado_release_agent_artifacts",
		"betterado_release_approval_history",
	} {
		require.Equal(t, 1, dataSourceCount[name], "%s must be registered once in DataSources()", name)
	}
}
