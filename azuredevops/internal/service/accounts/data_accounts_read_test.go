//go:build (all || data_accounts) && !exclude_data_accounts

package accounts

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/accounts"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAccountsMemberIDValidator(t *testing.T) {
	cases := []struct {
		name  string
		value types.String
		valid bool
	}{
		{"canonical guid", types.StringValue("11111111-1111-4111-8111-111111111111"), true},
		{"upper-case guid", types.StringValue("AAAAAAAA-1111-4111-8111-111111111111"), true},
		{"null", types.StringNull(), true},
		{"unknown", types.StringUnknown(), true},
		{"empty is unset", types.StringValue(""), true},
		{"graph subject descriptor", types.StringValue("aad.OTk5OTk5OTktMDAwMC0wMDAwLTAwMDAtMDAwMDAwMDAwMDAw"), false},
		{"free text", types.StringValue("not-a-guid"), false},
		{"truncated guid", types.StringValue("11111111-1111-4111-8111"), false},
		{"extra characters", types.StringValue("11111111-1111-4111-8111-111111111111-x"), false},
		{"whitespace", types.StringValue(" "), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := &validator.StringResponse{}
			accountsMemberIDValidator{}.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("member_id"), ConfigValue: tc.value}, resp)
			assert.Equal(t, !tc.valid, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
		})
	}
}

func TestAccountsSchemaMemberIDIsValidatedAndDescribedAsAnIdentityID(t *testing.T) {
	resp := &datasource.SchemaResponse{}
	NewAccountsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, resp)
	attr, ok := resp.Schema.Attributes["member_id"]
	require.True(t, ok)
	str, ok := attr.(dsschema.StringAttribute)
	require.True(t, ok)
	require.Len(t, str.Validators, 1, "member_id is validated at plan time, not only in Read")
	assert.IsType(t, accountsMemberIDValidator{}, str.Validators[0])
	assert.Contains(t, str.Description, "identity ID")
	assert.Contains(t, str.Description, "not a graph subject descriptor")
	assert.NotContains(t, str.Description, "subject descriptor (UUID)")
}

// accountsRead runs Read against the fixture with the given member_id config.
func accountsRead(t *testing.T, f *accountsFixture, orgURL string, memberID *string) (*datasource.ReadResponse, accountsDataModel) {
	t.Helper()
	ctx := context.Background()
	d := &accountsDataSource{client: &client.AggregatedClient{
		OrganizationURL:    orgURL,
		AccountsClient:     f.global,
		ProfileClient:      f.globalProfile,
		OrganizationClient: f.organization,
		LocationClient:     f.location,
		VSSPSHostClient:    f.sources(orgURL).hosts,
	}}

	schemaResp := &datasource.SchemaResponse{}
	d.Schema(ctx, datasource.SchemaRequest{}, schemaResp)
	objType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	member := tftypes.NewValue(tftypes.String, nil)
	if memberID != nil {
		member = tftypes.NewValue(tftypes.String, *memberID)
	}
	cfg := tftypes.NewValue(objType, map[string]tftypes.Value{
		"id":        tftypes.NewValue(tftypes.String, nil),
		"member_id": member,
		"accounts":  tftypes.NewValue(objType.AttributeTypes["accounts"], nil),
	})
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: cfg}}, resp)

	var model accountsDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, &model).HasError())
	}
	return resp, model
}

func accountsWarnings(d diag.Diagnostics) diag.Diagnostics { return d.Warnings() }

func TestAccountsRead_ListedAccountsRaiseNoWarning(t *testing.T) {
	f := newAccountsFixture()
	f.global.err, f.global.listed = nil, accountsListed(accountsTestOrgID, "fabrikam", "https://dev.azure.com/fabrikam/", "organization", "fabrikam")

	resp, model := accountsRead(t, f, accountsTestOrgURL, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, resp.Diagnostics)
	assert.Equal(t, "accounts", model.ID.ValueString())
	require.Len(t, model.Accounts, 1)
	assert.Equal(t, accountsTestOrgID.String(), model.Accounts[0].AccountID.ValueString())
}

func TestAccountsRead_FallbackIsAWarningThatNamesTheFailures(t *testing.T) {
	f := newAccountsFixture()
	f.organization.err, f.organization.org = nil, &organization.Organization{Id: accountsStr(accountsTestOrgID.String()), Name: accountsStr("fabrikam")}

	resp, model := accountsRead(t, f, accountsTestOrgURL, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	warnings := accountsWarnings(resp.Diagnostics)
	require.Len(t, warnings, 1, "the synthesized answer must not be silent")
	assert.Contains(t, warnings[0].Detail(), "Organization/Collections/Me")
	assert.Contains(t, warnings[0].Detail(), "HTTP 401 on the global host")
	assert.Contains(t, warnings[0].Detail(), "HTTP 404 on the organization host")
	require.Len(t, model.Accounts, 1)
	assert.Equal(t, accountsTestOrgID.String(), model.Accounts[0].AccountID.ValueString())
}

func TestAccountsRead_AllSourcesFailingIsAnErrorWithTheCauses(t *testing.T) {
	f := newAccountsFixture()
	resp, _ := accountsRead(t, f, accountsTestOrgURL, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "HTTP 401 on the global host")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "connection data refused")
}

func TestAccountsRead_NamedMemberFiltersTheList(t *testing.T) {
	f := newAccountsFixture()
	f.global.err, f.global.listed = nil, &[]accounts.Account{}
	member := accountsTestOther.String()

	resp, model := accountsRead(t, f, accountsTestOrgURL, &member)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, f.global.gotArgs.MemberId)
	assert.Equal(t, accountsTestOther, *f.global.gotArgs.MemberId)
	assert.Empty(t, model.Accounts)
	assert.Equal(t, member, model.MemberID.ValueString())
}

func TestAccountsRead_MalformedMemberIsRefused(t *testing.T) {
	f := newAccountsFixture()
	bad := "not-a-guid"
	resp, _ := accountsRead(t, f, accountsTestOrgURL, &bad)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, 0, f.global.calls)
}

func TestAccountsRead_UnconfiguredClient(t *testing.T) {
	d := &accountsDataSource{}
	resp := &datasource.ReadResponse{}
	d.Read(context.Background(), datasource.ReadRequest{}, resp)
	require.True(t, resp.Diagnostics.HasError())
}
