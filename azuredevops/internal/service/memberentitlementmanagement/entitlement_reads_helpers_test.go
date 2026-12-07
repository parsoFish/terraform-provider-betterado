//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

// entitlementReadsTestConfig builds the Terraform config a data source receives from
// a model holding only the practitioner's inputs.
func entitlementReadsTestConfig(t *testing.T, ds datasource.DataSource, input any) tfsdk.Config {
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

// entitlementReadsTestRead configures the data source with clients, reads it with the
// given input model and decodes the resulting state into output.
func entitlementReadsTestRead(t *testing.T, ds datasource.DataSource, clients *client.AggregatedClient, input, output any) datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	config := entitlementReadsTestConfig(t, ds, input)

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

// entitlementReadsTestConfigure checks that Configure accepts the aggregated client and
// rejects any other provider data.
func entitlementReadsTestConfigure(t *testing.T, ds datasource.DataSource) {
	t.Helper()
	ctx := context.Background()
	configurable, ok := ds.(datasource.DataSourceWithConfigure)
	require.True(t, ok)

	var nilResp datasource.ConfigureResponse
	configurable.Configure(ctx, datasource.ConfigureRequest{ProviderData: nil}, &nilResp)
	require.False(t, nilResp.Diagnostics.HasError(), "nil provider data is the pre-configure call")

	var wrongResp datasource.ConfigureResponse
	configurable.Configure(ctx, datasource.ConfigureRequest{ProviderData: "not a client"}, &wrongResp)
	require.True(t, wrongResp.Diagnostics.HasError(), "unexpected provider data must be reported")
}

// entitlementReadsTestValidate runs the validators of one string attribute on a value
// and reports whether any of them rejects it.
func entitlementReadsTestValidate(t *testing.T, ds datasource.DataSource, attribute, value string) bool {
	t.Helper()
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	attr, ok := schemaResp.Schema.Attributes[attribute]
	require.True(t, ok, "attribute %s", attribute)
	withValidators, ok := attr.(interface{ StringValidators() []validator.String })
	require.True(t, ok, "attribute %s is not a string with validators", attribute)

	rejected := false
	for _, v := range withValidators.StringValidators() {
		var resp validator.StringResponse
		v.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
		rejected = rejected || resp.Diagnostics.HasError()
	}
	return rejected
}
