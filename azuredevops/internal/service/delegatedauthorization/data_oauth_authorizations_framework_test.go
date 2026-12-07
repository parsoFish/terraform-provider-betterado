//go:build all || delegatedauthorization

package delegatedauthorization

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	sdk "github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type oauthAuthorizationsFakeClient struct {
	current    uuid.UUID
	currentErr error
	list       []sdk.Authorization
	listErr    error
	listedFor  []uuid.UUID
}

func (f *oauthAuthorizationsFakeClient) ListAuthorizations(_ context.Context, user uuid.UUID) ([]sdk.Authorization, error) {
	f.listedFor = append(f.listedFor, user)
	return f.list, f.listErr
}

func (f *oauthAuthorizationsFakeClient) CurrentUserID(context.Context) (uuid.UUID, error) {
	return f.current, f.currentErr
}

// oauthAuthorizationsRead runs Read with the user_id config (null when empty).
func oauthAuthorizationsRead(t *testing.T, c *client.AggregatedClient, userID string) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := NewOAuthAuthorizationsDataSource()
	if c != nil {
		ds.(*oauthAuthorizationsDataSource).client = c
	}
	var sResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "%v", sResp.Diagnostics)
	require.Empty(t, sResp.Schema.ValidateImplementation(ctx))
	typ := sResp.Schema.Type().TerraformType(ctx)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.(tftypes.Object).AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	if userID != "" {
		vals["user_id"] = tftypes.NewValue(tftypes.String, userID)
	}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}}, resp)
	return resp
}

func oauthAuthorizationsEntries(t *testing.T, resp *datasource.ReadResponse) []map[string]string {
	t.Helper()
	var list types.List
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorizations"), &list).HasError())
	out := []map[string]string{}
	for _, el := range list.Elements() {
		entry := map[string]string{}
		for k, v := range el.(types.Object).Attributes() {
			switch typed := v.(type) {
			case types.String:
				if typed.IsNull() {
					entry[k] = "<null>"
				} else {
					entry[k] = typed.ValueString()
				}
			case types.Bool:
				if typed.IsNull() {
					entry[k] = "<null>"
				} else if typed.ValueBool() {
					entry[k] = "true"
				} else {
					entry[k] = "false"
				}
			}
		}
		out = append(out, entry)
	}
	return out
}

func oauthAuthorizationsStr(s string) *string { return &s }

func oauthAuthorizationsBool(b bool) *bool { return &b }

func oauthAuthorizationsAt(year int) *azuredevops.Time {
	return &azuredevops.Time{Time: time.Date(year, 2, 3, 4, 5, 6, 0, time.UTC)}
}

func oauthAuthorizationsState(t *testing.T, resp *datasource.ReadResponse, attribute string) string {
	t.Helper()
	var v string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root(attribute), &v).HasError())
	return v
}

func TestOAuthAuthorizationsDataSource_MapsEveryFieldOrderedByAuthorizationID(t *testing.T) {
	user, ident, reg := uuid.New(), uuid.New(), uuid.New()
	low := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	high := uuid.MustParse("ffffffff-0000-0000-0000-000000000001")
	fake := &oauthAuthorizationsFakeClient{list: []sdk.Authorization{
		{AuthorizationId: &high, Scopes: oauthAuthorizationsStr("vso.work")},
		{
			AccessIssued: oauthAuthorizationsAt(2026), Audience: oauthAuthorizationsStr("app.vstoken.visualstudio.com"),
			AuthorizationId: &low, IdentityId: &ident, IsAccessUsed: oauthAuthorizationsBool(true), IsValid: oauthAuthorizationsBool(false),
			RedirectUri: oauthAuthorizationsStr("https://app.contoso.example/cb"), RegistrationId: &reg,
			Scopes: oauthAuthorizationsStr("vso.code vso.build"), Source: oauthAuthorizationsStr("oauth"),
			ValidFrom: oauthAuthorizationsAt(2026), ValidTo: oauthAuthorizationsAt(2027),
		},
	}}
	resp := oauthAuthorizationsRead(t, &client.AggregatedClient{OAuthAuthorizationsClient: fake}, user.String())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, []uuid.UUID{user}, fake.listedFor)
	assert.Equal(t, user.String(), oauthAuthorizationsState(t, resp, "id"))
	assert.Equal(t, user.String(), oauthAuthorizationsState(t, resp, "user_id"))

	entries := oauthAuthorizationsEntries(t, resp)
	require.Len(t, entries, 2)
	assert.Equal(t, map[string]string{
		"access_issued": "2026-02-03T04:05:06Z", "audience": "app.vstoken.visualstudio.com",
		"authorization_id": low.String(), "identity_id": ident.String(), "is_access_used": "true", "is_valid": "false",
		"redirect_uri": "https://app.contoso.example/cb", "registration_id": reg.String(),
		"scopes": "vso.code vso.build", "source": "oauth", "valid_from": "2026-02-03T04:05:06Z", "valid_to": "2027-02-03T04:05:06Z",
	}, entries[0])
	assert.Equal(t, high.String(), entries[1]["authorization_id"])
	for _, field := range []string{"access_issued", "audience", "identity_id", "is_access_used", "is_valid", "redirect_uri", "registration_id", "source", "valid_from", "valid_to"} {
		assert.Equal(t, "<null>", entries[1][field], "a field the service leaves out is null: %s", field)
	}
}

func TestOAuthAuthorizationsDataSource_DefaultsToTheSignedInUser(t *testing.T) {
	me := uuid.New()
	fake := &oauthAuthorizationsFakeClient{current: me}
	resp := oauthAuthorizationsRead(t, &client.AggregatedClient{OAuthAuthorizationsClient: fake}, "")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []uuid.UUID{me}, fake.listedFor)
	assert.Equal(t, me.String(), oauthAuthorizationsState(t, resp, "user_id"))
	assert.Equal(t, me.String(), oauthAuthorizationsState(t, resp, "id"))
}

func TestOAuthAuthorizationsDataSource_NoAuthorizationsIsAnEmptyList(t *testing.T) {
	resp := oauthAuthorizationsRead(t, &client.AggregatedClient{OAuthAuthorizationsClient: &oauthAuthorizationsFakeClient{current: uuid.New()}}, "")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var list types.List
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorizations"), &list).HasError())
	assert.False(t, list.IsNull(), "an empty list, not null")
	assert.Empty(t, list.Elements())
}

func TestOAuthAuthorizationsDataSource_ReturnsTheClientErrors(t *testing.T) {
	resp := oauthAuthorizationsRead(t, &client.AggregatedClient{OAuthAuthorizationsClient: &oauthAuthorizationsFakeClient{listErr: errors.New("kaboom")}}, uuid.NewString())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")

	fake := &oauthAuthorizationsFakeClient{currentErr: errors.New("no profile")}
	resp = oauthAuthorizationsRead(t, &client.AggregatedClient{OAuthAuthorizationsClient: fake}, "")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no profile")
	assert.Empty(t, fake.listedFor, "no list is requested without a user")
}

func TestOAuthAuthorizationsDataSource_NeedsAConfiguredClient(t *testing.T) {
	assert.True(t, oauthAuthorizationsRead(t, nil, "").Diagnostics.HasError())
	assert.True(t, oauthAuthorizationsRead(t, &client.AggregatedClient{}, "").Diagnostics.HasError())
}

func TestOAuthAuthorizationsDataSource_UserIDValidator(t *testing.T) {
	var sResp datasource.SchemaResponse
	NewOAuthAuthorizationsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sResp)
	userID, ok := sResp.Schema.Attributes["user_id"].(interface{ StringValidators() []validator.String })
	require.True(t, ok)
	validators := userID.StringValidators()
	require.NotEmpty(t, validators)

	check := func(value string) bool {
		req := validator.StringRequest{Path: path.Root("user_id"), ConfigValue: types.StringValue(value)}
		for _, v := range validators {
			var resp validator.StringResponse
			v.ValidateString(context.Background(), req, &resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	assert.True(t, check(uuid.NewString()))
	for _, bad := range []string{"me", "abc", "", "00000000-0000-0000-0000-00000000000g", uuid.NewString() + "0"} {
		assert.False(t, check(bad), "%q must be rejected", bad)
	}
}

func TestOAuthAuthorizationsDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewOAuthAuthorizationsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_oauth_authorizations", resp.TypeName)
}
