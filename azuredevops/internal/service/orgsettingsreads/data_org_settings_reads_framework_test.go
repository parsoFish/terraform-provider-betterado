//go:build all || orgsettingsreads

package orgsettingsreads

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	readsclient "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgsettingsreads"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const orgSettingsReadsTestOrg = "https://dev.azure.com/contoso"

// orgSettingsReadsFake is a readsclient.Client that answers with what it holds.
type orgSettingsReadsFake struct {
	streams       []readsclient.AuditStream
	registrations []readsclient.OAuthAppRegistration
	entra         *readsclient.EntraAppInfo
	policy        *readsclient.PolicyInformation
	err           error
	askedFor      []string
}

func (f *orgSettingsReadsFake) ListAuditStreams(context.Context) ([]readsclient.AuditStream, error) {
	return f.streams, f.err
}

func (f *orgSettingsReadsFake) ListOAuthAppRegistrations(context.Context) ([]readsclient.OAuthAppRegistration, error) {
	return f.registrations, f.err
}

func (f *orgSettingsReadsFake) GetEntraAppInfo(context.Context) (*readsclient.EntraAppInfo, error) {
	return f.entra, f.err
}

func (f *orgSettingsReadsFake) GetOrganizationPolicyInformation(_ context.Context, name string) (*readsclient.PolicyInformation, error) {
	f.askedFor = append(f.askedFor, "organization:"+name)
	return f.policy, f.err
}

func (f *orgSettingsReadsFake) GetTenantPolicyInformation(_ context.Context, name string) (*readsclient.PolicyInformation, error) {
	f.askedFor = append(f.askedFor, "tenant:"+name)
	return f.policy, f.err
}

func orgSettingsReadsAggregate(fake readsclient.Client) *client.AggregatedClient {
	return &client.AggregatedClient{OrgSettingsReadsClient: fake, OrganizationURL: orgSettingsReadsTestOrg, Ctx: context.Background()}
}

// orgSettingsReadsRead configures the data source with c (when not nil), reads
// it with the given configuration values and returns the response.
func orgSettingsReadsRead(t *testing.T, ds datasource.DataSource, c *client.AggregatedClient, config map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	if c != nil {
		var cr datasource.ConfigureResponse
		ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: c}, &cr)
		require.False(t, cr.Diagnostics.HasError(), "%v", cr.Diagnostics)
	}
	var sResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "%v", sResp.Diagnostics)
	require.Empty(t, sResp.Schema.ValidateImplementation(ctx))
	typ := sResp.Schema.Type().TerraformType(ctx)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.(tftypes.Object).AttributeTypes {
		if v, ok := config[name]; ok {
			vals[name] = v
			continue
		}
		vals[name] = tftypes.NewValue(at, nil)
	}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}}, resp)
	return resp
}

func orgSettingsReadsString(resp *datasource.ReadResponse, name string) string {
	var v string
	_ = resp.State.GetAttribute(context.Background(), path.Root(name), &v)
	return v
}

func TestOrgSettingsReadsDataSources_Metadata(t *testing.T) {
	want := map[string]datasource.DataSource{
		"betterado_audit_streams":                   NewAuditStreamsDataSource(),
		"betterado_oauth_app_registrations":         NewOAuthAppRegistrationsDataSource(),
		"betterado_entra_app_info":                  NewEntraAppInfoDataSource(),
		"betterado_organization_policy_information": NewOrganizationPolicyInformationDataSource(),
		"betterado_tenant_policy_information":       NewTenantPolicyInformationDataSource(),
	}
	for name, ds := range want {
		var resp datasource.MetadataResponse
		ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		assert.Equal(t, name, resp.TypeName)
	}
}

func TestOrgSettingsReadsDataSources_NeedAConfiguredClient(t *testing.T) {
	for name, ds := range map[string]datasource.DataSource{
		"audit":        NewAuditStreamsDataSource(),
		"registration": NewOAuthAppRegistrationsDataSource(),
		"entra":        NewEntraAppInfoDataSource(),
		"org policy":   NewOrganizationPolicyInformationDataSource(),
		"tenant":       NewTenantPolicyInformationDataSource(),
	} {
		resp := orgSettingsReadsRead(t, ds, nil, map[string]tftypes.Value{"policy_name": tftypes.NewValue(tftypes.String, "Policy.X")})
		assert.True(t, resp.Diagnostics.HasError(), name)
	}
}

func TestOrgSettingsReadsDataSources_ReturnTheClientError(t *testing.T) {
	fake := &orgSettingsReadsFake{err: errors.New("kaboom")}
	c := orgSettingsReadsAggregate(fake)
	policy := map[string]tftypes.Value{"policy_name": tftypes.NewValue(tftypes.String, "Policy.X")}
	for name, ds := range map[string]datasource.DataSource{
		"audit":        NewAuditStreamsDataSource(),
		"registration": NewOAuthAppRegistrationsDataSource(),
		"entra":        NewEntraAppInfoDataSource(),
		"org policy":   NewOrganizationPolicyInformationDataSource(),
		"tenant":       NewTenantPolicyInformationDataSource(),
	} {
		resp := orgSettingsReadsRead(t, ds, c, policy)
		require.True(t, resp.Diagnostics.HasError(), name)
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom", name)
	}
}

func TestAuditStreamsDataSource_ListsOrderedByIDWithoutSinkInputs(t *testing.T) {
	fake := &orgSettingsReadsFake{streams: []readsclient.AuditStream{
		{ID: 9, ConsumerType: "Splunk", DisplayName: "b", Status: "enabled", CreatedTime: "2026-02-03T04:05:06Z"},
		{ID: 2, ConsumerType: "AzureEventHub", DisplayName: "a", Status: "disabledByUser", StatusReason: "by hand"},
	}}
	resp := orgSettingsReadsRead(t, NewAuditStreamsDataSource(), orgSettingsReadsAggregate(fake), nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, orgSettingsReadsTestOrg, orgSettingsReadsString(resp, "id"))

	var streams []orgSettingsReadsAuditStreamEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("streams"), &streams).HasError())
	require.Len(t, streams, 2)
	assert.EqualValues(t, 2, streams[0].StreamID.ValueInt64())
	assert.Equal(t, "AzureEventHub", streams[0].ConsumerType.ValueString())
	assert.Equal(t, "by hand", streams[0].StatusReason.ValueString())
	assert.EqualValues(t, 9, streams[1].StreamID.ValueInt64())
	assert.Equal(t, "2026-02-03T04:05:06Z", streams[1].CreatedTime.ValueString())

	var schemaResp datasource.SchemaResponse
	NewAuditStreamsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	nested := schemaResp.Schema.Attributes["streams"].GetType().String()
	assert.NotContains(t, nested, "consumer_inputs", "the sink inputs hold credentials and are never exposed")
}

func TestAuditStreamsDataSource_NoStreamsIsAnEmptyList(t *testing.T) {
	resp := orgSettingsReadsRead(t, NewAuditStreamsDataSource(), orgSettingsReadsAggregate(&orgSettingsReadsFake{}), nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var streams []orgSettingsReadsAuditStreamEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("streams"), &streams).HasError())
	assert.NotNil(t, streams)
	assert.Empty(t, streams)
}

func TestOAuthAppRegistrationsDataSource_ListsOrderedByIDWithoutTheSecret(t *testing.T) {
	fake := &orgSettingsReadsFake{registrations: []readsclient.OAuthAppRegistration{
		{RegistrationID: "bbbb", RegistrationName: "Fabrikam", RedirectURIs: []string{"https://a.example/cb"}, TenantIDs: []string{"t1", "t2"}, IsValid: true, SecretValidTo: "2027-01-01T00:00:00Z"},
		{RegistrationID: "aaaa", RegistrationName: "Contoso Web", Scopes: "vso.work vso.code", ClientType: "confidential", IsWellKnown: true},
	}}
	resp := orgSettingsReadsRead(t, NewOAuthAppRegistrationsDataSource(), orgSettingsReadsAggregate(fake), nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, orgSettingsReadsTestOrg, orgSettingsReadsString(resp, "id"))

	var regs []orgSettingsReadsRegistrationEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("registrations"), &regs).HasError())
	require.Len(t, regs, 2)
	assert.Equal(t, "aaaa", regs[0].RegistrationID.ValueString())
	assert.Equal(t, "vso.work vso.code", regs[0].Scopes.ValueString())
	assert.True(t, regs[0].IsWellKnown.ValueBool())
	assert.Equal(t, "bbbb", regs[1].RegistrationID.ValueString())
	assert.True(t, regs[1].IsValid.ValueBool())
	assert.Len(t, regs[1].TenantIDs.Elements(), 2)
	assert.Len(t, regs[1].RedirectURIs.Elements(), 1)
	assert.Equal(t, "2027-01-01T00:00:00Z", regs[1].SecretValidTo.ValueString())

	var schemaResp datasource.SchemaResponse
	NewOAuthAppRegistrationsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	nested := schemaResp.Schema.Attributes["registrations"].GetType().String()
	assert.NotContains(t, nested, `"secret"`, "the client secret is never exposed")
}

func TestOAuthAppRegistrationsDataSource_NoRegistrationsIsAnEmptyList(t *testing.T) {
	resp := orgSettingsReadsRead(t, NewOAuthAppRegistrationsDataSource(), orgSettingsReadsAggregate(&orgSettingsReadsFake{}), nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var regs []orgSettingsReadsRegistrationEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("registrations"), &regs).HasError())
	assert.NotNil(t, regs)
	assert.Empty(t, regs)
}

func TestEntraAppInfoDataSource_ExposesTheAnswer(t *testing.T) {
	fake := &orgSettingsReadsFake{entra: &readsclient.EntraAppInfo{JSON: `{"appId":"abc","n":{"x":1}}`, Properties: map[string]string{"appId": "abc"}}}
	resp := orgSettingsReadsRead(t, NewEntraAppInfoDataSource(), orgSettingsReadsAggregate(fake), nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, orgSettingsReadsTestOrg, orgSettingsReadsString(resp, "id"))
	assert.JSONEq(t, `{"appId":"abc","n":{"x":1}}`, orgSettingsReadsString(resp, "info_json"))
	var props map[string]string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("properties"), &props).HasError())
	assert.Equal(t, map[string]string{"appId": "abc"}, props)
}

func TestEntraAppInfoDataSource_AnAnswerWithoutABodyIsAnError(t *testing.T) {
	resp := orgSettingsReadsRead(t, NewEntraAppInfoDataSource(), orgSettingsReadsAggregate(&orgSettingsReadsFake{}), nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "No Entra app info")
}

func TestPolicyInformationDataSources_ReadByName(t *testing.T) {
	cases := map[string]struct {
		ds     datasource.DataSource
		prefix string
	}{
		"organization": {NewOrganizationPolicyInformationDataSource(), "organization:"},
		"tenant":       {NewTenantPolicyInformationDataSource(), "tenant:"},
	}
	for name, tc := range cases {
		fake := &orgSettingsReadsFake{policy: &readsclient.PolicyInformation{Name: "Policy.AllowAnonymousAccess", Description: "controls public projects", MoreInfoLink: "https://learn.example/x"}}
		resp := orgSettingsReadsRead(t, tc.ds, orgSettingsReadsAggregate(fake), map[string]tftypes.Value{"policy_name": tftypes.NewValue(tftypes.String, "Policy.AllowAnonymousAccess")})
		require.False(t, resp.Diagnostics.HasError(), "%s: %v", name, resp.Diagnostics)
		assert.Equal(t, []string{tc.prefix + "Policy.AllowAnonymousAccess"}, fake.askedFor, name)
		assert.Equal(t, "Policy.AllowAnonymousAccess", orgSettingsReadsString(resp, "id"), name)
		assert.Equal(t, "Policy.AllowAnonymousAccess", orgSettingsReadsString(resp, "name"), name)
		assert.Equal(t, "controls public projects", orgSettingsReadsString(resp, "description"), name)
		assert.Equal(t, "https://learn.example/x", orgSettingsReadsString(resp, "more_info_link"), name)
		var known bool
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("is_known"), &known).HasError())
		assert.True(t, known, name)
	}
}

func TestPolicyInformationDataSources_ADescriptionlessAnswerIsNotKnown(t *testing.T) {
	fake := &orgSettingsReadsFake{policy: &readsclient.PolicyInformation{Name: "Nope"}}
	resp := orgSettingsReadsRead(t, NewOrganizationPolicyInformationDataSource(), orgSettingsReadsAggregate(fake), map[string]tftypes.Value{"policy_name": tftypes.NewValue(tftypes.String, "Nope")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var known bool
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("is_known"), &known).HasError())
	assert.False(t, known)
	assert.Equal(t, "", orgSettingsReadsString(resp, "description"))
}

func TestPolicyInformationDataSources_PolicyNameValidator(t *testing.T) {
	var schemaResp datasource.SchemaResponse
	NewTenantPolicyInformationDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	attr := schemaResp.Schema.Attributes["policy_name"]
	require.True(t, attr.IsRequired())
	for _, ok := range []string{"Policy.AllowAnonymousAccess", "AllowOrgAccessOutsideTenant", "a-b_c.1"} {
		assert.True(t, orgSettingsReadsPolicyNamePattern.MatchString(ok), ok)
	}
	for _, bad := range []string{"", "1abc", "has space", "a/b", "../x", "a?b"} {
		assert.False(t, orgSettingsReadsPolicyNamePattern.MatchString(bad), bad)
	}
}
