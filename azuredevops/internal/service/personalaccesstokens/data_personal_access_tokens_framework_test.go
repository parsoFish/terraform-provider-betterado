//go:build all || personalaccesstokens

package personalaccesstokens

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tokenadmin"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// personalAccessTokensFakeClient serves the pages in order and records every call.
// The embedded interface stands in for the token routes the data source never calls.
type personalAccessTokensFakeClient struct {
	tokenadmin.Client
	pages []*tokenadmin.TokenAdminPagedSessionTokens
	err   error
	calls []tokenadmin.ListPersonalAccessTokensArgs
}

func (f *personalAccessTokensFakeClient) CreateRevocationRule(context.Context, tokenadmin.CreateRevocationRuleArgs) error {
	return errors.New("the data source never creates a revocation rule")
}

func (f *personalAccessTokensFakeClient) RevokeAuthorizations(context.Context, tokenadmin.RevokeAuthorizationsArgs) error {
	return errors.New("the data source never revokes an authorization")
}

func (f *personalAccessTokensFakeClient) ListPersonalAccessTokens(_ context.Context, args tokenadmin.ListPersonalAccessTokensArgs) (*tokenadmin.TokenAdminPagedSessionTokens, error) {
	f.calls = append(f.calls, args)
	if f.err != nil {
		return nil, f.err
	}
	if len(f.calls) > len(f.pages) {
		return nil, errors.New("more pages requested than the fake holds")
	}
	return f.pages[len(f.calls)-1], nil
}

func personalAccessTokensConfig(descriptor string, isPublic *bool, pageSize *int64) map[string]tftypes.Value {
	cfg := map[string]tftypes.Value{
		"subject_descriptor": tftypes.NewValue(tftypes.String, descriptor),
	}
	if isPublic != nil {
		cfg["is_public_filter"] = tftypes.NewValue(tftypes.Bool, *isPublic)
	}
	if pageSize != nil {
		cfg["page_size"] = tftypes.NewValue(tftypes.Number, *pageSize)
	}
	return cfg
}

func personalAccessTokensRun(t *testing.T, c *client.AggregatedClient, cfg map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := NewPersonalAccessTokensDataSource()
	if c != nil {
		ds.(*PersonalAccessTokensDataSource).client = c
	}
	var sResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "%v", sResp.Diagnostics)
	require.Empty(t, sResp.Schema.ValidateImplementation(ctx))
	typ := sResp.Schema.Type().TerraformType(ctx)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.(tftypes.Object).AttributeTypes {
		if v, ok := cfg[name]; ok {
			vals[name] = v
			continue
		}
		vals[name] = tftypes.NewValue(at, nil)
	}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}}, resp)
	return resp
}

func personalAccessTokensGUID(n byte) uuid.UUID { return uuid.UUID{15: n} }

func personalAccessTokensStr(s string) *string { return &s }

func personalAccessTokensToken(n byte, display string) delegatedauthorization.SessionToken {
	validFrom := azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	validTo := azuredevops.Time{Time: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)}
	access, auth, client, host, user := personalAccessTokensGUID(n), personalAccessTokensGUID(n+100), personalAccessTokensGUID(n+110), personalAccessTokensGUID(n+120), personalAccessTokensGUID(n+130)
	targets := []uuid.UUID{personalAccessTokensGUID(200), personalAccessTokensGUID(201)}
	claims := map[string]string{"aud": "x"}
	valid, public := true, false
	return delegatedauthorization.SessionToken{
		AccessId: &access, AuthorizationId: &auth, ClientId: &client, HostAuthorizationId: &host, UserId: &user,
		DisplayName: &display, Scope: personalAccessTokensStr("vso.code vso.build"), Source: personalAccessTokensStr("web"),
		TargetAccounts: &targets, Claims: &claims, ValidFrom: &validFrom, ValidTo: &validTo,
		IsValid: &valid, IsPublic: &public,
		// the service never returns these two; the data source must not expose them even if it did.
		Token: personalAccessTokensStr("secret-token-value"), AlternateToken: personalAccessTokensStr("secret-alternate"),
	}
}

func personalAccessTokensAgg(fake tokenadmin.Client) *client.AggregatedClient {
	return &client.AggregatedClient{TokenAdminClient: fake, Ctx: context.Background()}
}

func personalAccessTokensEntries(t *testing.T, resp *datasource.ReadResponse) []personalAccessTokenEntry {
	t.Helper()
	var tokens []personalAccessTokenEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("tokens"), &tokens).HasError())
	return tokens
}

func TestPersonalAccessTokensDataSource_MapsEveryFieldAndOmitsTheSecrets(t *testing.T) {
	page := &tokenadmin.TokenAdminPagedSessionTokens{Value: &[]delegatedauthorization.SessionToken{personalAccessTokensToken(1, "build agent")}}
	fake := &personalAccessTokensFakeClient{pages: []*tokenadmin.TokenAdminPagedSessionTokens{page}}
	resp := personalAccessTokensRun(t, personalAccessTokensAgg(fake), personalAccessTokensConfig("aad.example", nil, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var id string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, "aad.example", id)

	tokens := personalAccessTokensEntries(t, resp)
	require.Len(t, tokens, 1)
	got := tokens[0]
	assert.Equal(t, personalAccessTokensGUID(1).String(), got.AccessID.ValueString())
	assert.Equal(t, personalAccessTokensGUID(101).String(), got.AuthorizationID.ValueString())
	assert.Equal(t, "build agent", got.DisplayName.ValueString())
	assert.Equal(t, "vso.code vso.build", got.Scope.ValueString())
	assert.Equal(t, "web", got.Source.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", got.ValidFrom.ValueString())
	assert.Equal(t, "2027-01-02T03:04:05Z", got.ValidTo.ValueString())
	assert.True(t, got.IsValid.ValueBool())
	assert.False(t, got.IsPublic.ValueBool())
	assert.Equal(t, personalAccessTokensGUID(131).String(), got.UserID.ValueString())
	assert.Equal(t, personalAccessTokensGUID(111).String(), got.ClientID.ValueString())
	assert.Equal(t, personalAccessTokensGUID(121).String(), got.HostAuthorizationID.ValueString())
	assert.Equal(t, []types.String{types.StringValue(personalAccessTokensGUID(200).String()), types.StringValue(personalAccessTokensGUID(201).String())}, got.TargetAccounts)
	assert.Equal(t, map[string]types.String{"aud": types.StringValue("x")}, got.Claims)
	assert.True(t, got.PublicData.IsNull())

	// the secret values are not part of the schema at all
	var sResp datasource.SchemaResponse
	NewPersonalAccessTokensDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sResp)
	nested := sResp.Schema.Attributes["tokens"].GetType().String()
	assert.NotContains(t, nested, "\"token\"")
	assert.NotContains(t, nested, "alternate_token")
}

func TestPersonalAccessTokensDataSource_PassesTheInputsAndFollowsTheContinuationToken(t *testing.T) {
	cont1, cont2 := personalAccessTokensGUID(77), personalAccessTokensGUID(78)
	fake := &personalAccessTokensFakeClient{pages: []*tokenadmin.TokenAdminPagedSessionTokens{
		{ContinuationToken: &cont1, Value: &[]delegatedauthorization.SessionToken{personalAccessTokensToken(3, "c")}},
		{ContinuationToken: &cont2, Value: &[]delegatedauthorization.SessionToken{personalAccessTokensToken(1, "a")}},
		{Value: &[]delegatedauthorization.SessionToken{personalAccessTokensToken(2, "b")}},
	}}
	isPublic, pageSize := true, int64(2)
	resp := personalAccessTokensRun(t, personalAccessTokensAgg(fake), personalAccessTokensConfig("aad.example", &isPublic, &pageSize))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.calls, 3)
	assert.Nil(t, fake.calls[0].ContinuationToken)
	require.NotNil(t, fake.calls[1].ContinuationToken)
	assert.Equal(t, cont1.String(), *fake.calls[1].ContinuationToken)
	assert.Equal(t, cont2.String(), *fake.calls[2].ContinuationToken)
	for _, call := range fake.calls {
		assert.Equal(t, "aad.example", *call.SubjectDescriptor)
		assert.True(t, *call.IsPublic)
		assert.Equal(t, 2, *call.PageSize)
	}

	tokens := personalAccessTokensEntries(t, resp)
	require.Len(t, tokens, 3)
	// ordered by authorization ID so the order never depends on the page layout
	assert.Equal(t, []string{"a", "b", "c"}, []string{tokens[0].DisplayName.ValueString(), tokens[1].DisplayName.ValueString(), tokens[2].DisplayName.ValueString()})
}

func TestPersonalAccessTokensDataSource_OmittedFiltersAreNotSent(t *testing.T) {
	fake := &personalAccessTokensFakeClient{pages: []*tokenadmin.TokenAdminPagedSessionTokens{{}}}
	resp := personalAccessTokensRun(t, personalAccessTokensAgg(fake), personalAccessTokensConfig("aad.example", nil, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, fake.calls, 1)
	assert.Nil(t, fake.calls[0].IsPublic)
	assert.Nil(t, fake.calls[0].PageSize)
	tokens := personalAccessTokensEntries(t, resp)
	assert.NotNil(t, tokens)
	assert.Empty(t, tokens)
}

func TestPersonalAccessTokensDataSource_AbsentFieldsAreNull(t *testing.T) {
	auth := personalAccessTokensGUID(9)
	page := &tokenadmin.TokenAdminPagedSessionTokens{Value: &[]delegatedauthorization.SessionToken{{AuthorizationId: &auth}}}
	resp := personalAccessTokensRun(t, personalAccessTokensAgg(&personalAccessTokensFakeClient{pages: []*tokenadmin.TokenAdminPagedSessionTokens{page}}), personalAccessTokensConfig("aad.example", nil, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	tokens := personalAccessTokensEntries(t, resp)
	require.Len(t, tokens, 1)
	assert.True(t, tokens[0].AccessID.IsNull())
	assert.True(t, tokens[0].ValidTo.IsNull())
	assert.True(t, tokens[0].IsValid.IsNull())
	assert.True(t, tokens[0].PublicData.IsNull())
	assert.Empty(t, tokens[0].TargetAccounts)
	assert.Empty(t, tokens[0].Claims)
}

func TestPersonalAccessTokensDataSource_StopsOnAContinuationTokenThatDoesNotAdvance(t *testing.T) {
	cont := personalAccessTokensGUID(5)
	loop := &tokenadmin.TokenAdminPagedSessionTokens{ContinuationToken: &cont, Value: &[]delegatedauthorization.SessionToken{personalAccessTokensToken(1, "a")}}
	fake := &personalAccessTokensFakeClient{pages: []*tokenadmin.TokenAdminPagedSessionTokens{loop, loop, loop}}
	resp := personalAccessTokensRun(t, personalAccessTokensAgg(fake), personalAccessTokensConfig("aad.example", nil, nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "continuation token")
	assert.Len(t, fake.calls, 2)
}

func TestPersonalAccessTokensDataSource_APIErrorIsReturned(t *testing.T) {
	fake := &personalAccessTokensFakeClient{err: errors.New("boom: access denied")}
	resp := personalAccessTokensRun(t, personalAccessTokensAgg(fake), personalAccessTokensConfig("aad.example", nil, nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom: access denied")
}

func TestPersonalAccessTokensDataSource_UnconfiguredProviderIsAnError(t *testing.T) {
	resp := personalAccessTokensRun(t, nil, personalAccessTokensConfig("aad.example", nil, nil))
	require.True(t, resp.Diagnostics.HasError())
}

func personalAccessTokensRejectsInt64(ctx context.Context, attr dsschema.Attribute, value int64) bool {
	req := validator.Int64Request{Path: path.Root("page_size"), ConfigValue: types.Int64Value(value)}
	for _, v := range attr.(dsschema.Int64Attribute).Validators {
		var resp validator.Int64Response
		v.ValidateInt64(ctx, req, &resp)
		if resp.Diagnostics.HasError() {
			return true
		}
	}
	return false
}

func personalAccessTokensRejectsString(ctx context.Context, attr dsschema.Attribute, value string) bool {
	req := validator.StringRequest{Path: path.Root("subject_descriptor"), ConfigValue: types.StringValue(value)}
	for _, v := range attr.(dsschema.StringAttribute).Validators {
		var resp validator.StringResponse
		v.ValidateString(ctx, req, &resp)
		if resp.Diagnostics.HasError() {
			return true
		}
	}
	return false
}

func TestPersonalAccessTokensDataSource_SchemaValidators(t *testing.T) {
	ctx := context.Background()
	var sResp datasource.SchemaResponse
	NewPersonalAccessTokensDataSource().Schema(ctx, datasource.SchemaRequest{}, &sResp)

	// the service answers 400 outside 1..1000
	pageSize := sResp.Schema.Attributes["page_size"]
	for size, wantRejected := range map[int64]bool{0: true, -1: true, 1: false, 1000: false, 1001: true} {
		assert.Equal(t, wantRejected, personalAccessTokensRejectsInt64(ctx, pageSize, size), "page_size %d", size)
	}
	descriptor := sResp.Schema.Attributes["subject_descriptor"]
	assert.True(t, personalAccessTokensRejectsString(ctx, descriptor, ""), "an empty descriptor is rejected")
	assert.False(t, personalAccessTokensRejectsString(ctx, descriptor, "aad.example"))
}
