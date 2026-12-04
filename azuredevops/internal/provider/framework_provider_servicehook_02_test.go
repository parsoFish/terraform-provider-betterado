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

// TestFrameworkProvider_HasServicehookStorageQueuePipelinesResource asserts that
// betterado_servicehook_storage_queue_pipelines is registered and that its schema
// is valid (every attribute and block name, default and plan modifier).
func TestFrameworkProvider_HasServicehookStorageQueuePipelinesResource(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	found := false
	for _, factory := range prov.Resources(context.Background()) {
		r := factory()
		var metaResp resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		if metaResp.TypeName != "betterado_servicehook_storage_queue_pipelines" {
			continue
		}
		found = true

		var schemaResp resource.SchemaResponse
		r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
		require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
		require.False(t, schemaResp.Schema.ValidateImplementation(context.Background()).HasError())
	}
	require.True(t, found, "framework provider must register betterado_servicehook_storage_queue_pipelines")
}
