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

// TestFrameworkProvider_HasAccountsProfile03Organization asserts that the
// betterado_organization resource and data source are registered.
func TestFrameworkProvider_HasAccountsProfile03Organization(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")

	resProv, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	resources := map[string]bool{}
	for _, factory := range resProv.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		resources[metaResp.TypeName] = true
	}
	require.True(t, resources["betterado_organization"], "framework provider must register the betterado_organization resource")

	dsProv, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")
	dataSources := map[string]bool{}
	for _, factory := range dsProv.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		dataSources[metaResp.TypeName] = true
	}
	require.True(t, dataSources["betterado_organization"], "framework provider must register the betterado_organization data source")
}
