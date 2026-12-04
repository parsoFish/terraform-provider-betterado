//go:build all || data_extensions || data_extension_states || data_extension_scopes

package extensionmanagement

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

// extensionReadsTestConfig builds the Terraform config a data source receives from a
// model holding only the practitioner's inputs.
func extensionReadsTestConfig(t *testing.T, ds datasource.DataSource, input any) tfsdk.Config {
	t.Helper()
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "schema diagnostics: %v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError())

	state := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}
	require.False(t, state.Set(ctx, input).HasError())
	return tfsdk.Config{Schema: schemaResp.Schema, Raw: state.Raw}
}

// extensionReadsTestRead configures the data source with clients, reads it with the
// given input model and decodes the resulting state into output.
func extensionReadsTestRead(t *testing.T, ds datasource.DataSource, clients *client.AggregatedClient, input, output any) datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	config := extensionReadsTestConfig(t, ds, input)

	var configureResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: clients}, &configureResp)
	require.False(t, configureResp.Diagnostics.HasError(), "configure diagnostics: %v", configureResp.Diagnostics)

	resp := datasource.ReadResponse{
		State: tfsdk.State{Schema: config.Schema, Raw: tftypes.NewValue(config.Schema.Type().TerraformType(ctx), nil)},
	}
	ds.Read(ctx, datasource.ReadRequest{Config: config}, &resp)
	if !resp.Diagnostics.HasError() && output != nil {
		require.False(t, resp.State.Get(ctx, output).HasError())
	}
	return resp
}

// extensionReadsTestConfigure checks that Configure accepts the aggregated client and
// rejects any other provider data.
func extensionReadsTestConfigure(t *testing.T, ds datasource.DataSourceWithConfigure) {
	t.Helper()
	ctx := context.Background()

	var nilResp datasource.ConfigureResponse
	ds.Configure(ctx, datasource.ConfigureRequest{ProviderData: nil}, &nilResp)
	require.False(t, nilResp.Diagnostics.HasError(), "nil provider data is the pre-configure call")

	var wrongResp datasource.ConfigureResponse
	ds.Configure(ctx, datasource.ConfigureRequest{ProviderData: "not a client"}, &wrongResp)
	require.True(t, wrongResp.Diagnostics.HasError(), "unexpected provider data must be reported")
}
