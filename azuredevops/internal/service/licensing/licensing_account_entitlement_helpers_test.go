//go:build all || data_licensing_account_entitlement || data_licensing_account_entitlements

package licensing

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/licensingreads"
	"github.com/stretchr/testify/require"
)

// licensingAccountEntitlementTestConfig builds the Terraform config a data source
// receives from a model holding only the practitioner's inputs.
func licensingAccountEntitlementTestConfig(t *testing.T, ds datasource.DataSource, input any) tfsdk.Config {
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

// licensingAccountEntitlementTestRead configures the data source with clients, reads
// it with the given input model and decodes the resulting state into output.
func licensingAccountEntitlementTestRead(t *testing.T, ds datasource.DataSource, clients *client.AggregatedClient, input, output any) datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	config := licensingAccountEntitlementTestConfig(t, ds, input)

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

// licensingAccountEntitlementTestConfigure checks that Configure accepts the
// aggregated client and rejects any other provider data.
func licensingAccountEntitlementTestConfigure(t *testing.T, ds datasource.DataSourceWithConfigure) {
	t.Helper()
	ctx := context.Background()

	var nilResp datasource.ConfigureResponse
	ds.Configure(ctx, datasource.ConfigureRequest{ProviderData: nil}, &nilResp)
	require.False(t, nilResp.Diagnostics.HasError(), "nil provider data is the pre-configure call")

	var wrongResp datasource.ConfigureResponse
	ds.Configure(ctx, datasource.ConfigureRequest{ProviderData: "not a client"}, &wrongResp)
	require.True(t, wrongResp.Diagnostics.HasError(), "unexpected provider data must be reported")
}

func licensingAccountEntitlementTestStr(s string) *string { return &s }

// licensingAccountEntitlementTestEntitlement is a fully populated API licence.
func licensingAccountEntitlementTestEntitlement(userID string) licensingreads.AccountEntitlement {
	user := uuid.MustParse(userID)
	account := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	return licensingreads.AccountEntitlement{
		AccountId:            &account,
		UserId:               &user,
		License:              licensingAccountEntitlementTestStr("Account-Express"),
		AssignmentSource:     licensingAccountEntitlementTestStr("unknown"),
		Origin:               licensingAccountEntitlementTestStr("none"),
		Status:               licensingAccountEntitlementTestStr("active"),
		AssignmentDate:       licensingAccountEntitlementTestStr("2024-06-19T08:45:14.4587724+00:00"),
		LastAccessedDate:     licensingAccountEntitlementTestStr("2026-12-04T15:07:20.82178+00:00"),
		DateCreated:          licensingAccountEntitlementTestStr("2024-06-19T08:45:13.9900224+00:00"),
		LastUpdated:          licensingAccountEntitlementTestStr("2024-06-19T08:45:14.4587724+00:00"),
		ExternalLastSyncDate: licensingAccountEntitlementTestStr("0001-01-01T00:00:00+00:00"),
		User: &licensingreads.IdentityRef{
			DisplayName: licensingAccountEntitlementTestStr("Jane Doe"),
			UniqueName:  licensingAccountEntitlementTestStr("jane@fabrikam.example"),
			Descriptor:  licensingAccountEntitlementTestStr("aad.abc"),
			ImageUrl:    licensingAccountEntitlementTestStr("https://example.invalid/avatar"),
		},
	}
}
