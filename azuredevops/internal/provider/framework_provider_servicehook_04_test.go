//go:build all

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasServicehookSubscriptionDiagnostics asserts that
// betterado_servicehook_subscription_diagnostics is registered as a resource
// and as a data source.
func TestFrameworkProvider_HasServicehookSubscriptionDiagnostics(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	const name = "betterado_servicehook_subscription_diagnostics"
	foundResource := false
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		foundResource = foundResource || metaResp.TypeName == name
	}
	require.True(t, foundResource, "framework provider must register the %s resource", name)

	foundDataSource := false
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		foundDataSource = foundDataSource || metaResp.TypeName == name
	}
	require.True(t, foundDataSource, "framework provider must register the %s data source", name)
}
