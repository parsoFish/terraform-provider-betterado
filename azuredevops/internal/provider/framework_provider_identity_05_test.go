//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_RegistersIdentity05 asserts that the resource and data
// source of work package identity-05 are registered under their type names.
func TestFrameworkProvider_RegistersIdentity05(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	resources := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var resp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		resources[resp.TypeName] = true
	}
	assert.True(t, resources["betterado_identity_scope"], "resource betterado_identity_scope must be registered")

	dataSources := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var resp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		dataSources[resp.TypeName] = true
	}
	assert.True(t, dataSources["betterado_identity_scope"], "data source betterado_identity_scope must be registered")
}
