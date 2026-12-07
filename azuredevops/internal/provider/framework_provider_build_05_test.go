//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasBuild05DataSources asserts the build definitions, folders, information
// nodes, logs, option definitions and pipeline analysis data sources are registered.
func TestFrameworkProvider_HasBuild05DataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var resp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		registered[resp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_build_definitions",
		"betterado_build_folders",
		"betterado_build_information_nodes",
		"betterado_build_logs",
		"betterado_build_option_definitions",
		"betterado_build_pipeline_analysis",
	} {
		require.True(t, registered[name], "%s must be registered in DataSources()", name)
	}
}
