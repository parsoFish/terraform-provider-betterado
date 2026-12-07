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

// TestFrameworkProvider_HasBuild06DataSources asserts the run properties and run tags data sources
// and the four source provider data sources of the build area are registered.
func TestFrameworkProvider_HasBuild06DataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	registered := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var resp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		registered[resp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_build_run_properties",
		"betterado_build_run_tags",
		"betterado_build_source_branches",
		"betterado_build_source_providers",
		"betterado_build_source_pull_request",
		"betterado_build_source_repositories",
	} {
		require.True(t, registered[name], "%s must be registered in DataSources()", name)
	}
}
