//go:build all || licensing

package licensing

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

// licensingTestRead configures the data source with clients, reads it with the
// given input model and decodes the resulting state into output.
func licensingTestRead(t *testing.T, ds datasource.DataSource, clients *client.AggregatedClient, input, output any) datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "schema diagnostics: %v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError())

	configState := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}
	require.False(t, configState.Set(ctx, input).HasError())
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: configState.Raw}

	var configureResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: clients}, &configureResp)
	require.False(t, configureResp.Diagnostics.HasError(), "configure diagnostics: %v", configureResp.Diagnostics)

	resp := datasource.ReadResponse{
		State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)},
	}
	ds.Read(ctx, datasource.ReadRequest{Config: config}, &resp)
	if !resp.Diagnostics.HasError() && output != nil {
		require.False(t, resp.State.Get(ctx, output).HasError())
	}
	return resp
}

// licensingTestMetadata returns the type name a data source registers.
func licensingTestMetadata(ds datasource.DataSource) string {
	var resp datasource.MetadataResponse
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	return resp.TypeName
}

// licensingTestConfigure checks that Configure accepts the aggregated client
// and rejects any other provider data.
func licensingTestConfigure(t *testing.T, ds datasource.DataSource) {
	t.Helper()
	ctx := context.Background()
	c := ds.(datasource.DataSourceWithConfigure)

	var nilResp datasource.ConfigureResponse
	c.Configure(ctx, datasource.ConfigureRequest{ProviderData: nil}, &nilResp)
	require.False(t, nilResp.Diagnostics.HasError(), "nil provider data is the pre-configure call")

	var wrongResp datasource.ConfigureResponse
	c.Configure(ctx, datasource.ConfigureRequest{ProviderData: "not a client"}, &wrongResp)
	require.True(t, wrongResp.Diagnostics.HasError(), "unexpected provider data must be reported")

	var okResp datasource.ConfigureResponse
	c.Configure(ctx, datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{}}, &okResp)
	require.False(t, okResp.Diagnostics.HasError())
}

// licensingTestReadUnconfigured reads a data source that was never configured.
func licensingTestReadUnconfigured(t *testing.T, ds datasource.DataSource, input any) datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	configState := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}
	require.False(t, configState.Set(ctx, input).HasError())
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: configState.Raw}}, &resp)
	return resp
}
