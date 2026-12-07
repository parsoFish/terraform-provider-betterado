//go:build all || organizationpolicy

package organizationpolicy

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adoorganizationpolicy "github.com/microsoft/azure-devops-go-api/azuredevops/v7/organizationpolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// organizationPoliciesFakeClient answers GetPolicy from a map and records the names asked.
type organizationPoliciesFakeClient struct {
	policies map[string]*adoorganizationpolicy.Policy
	failOn   string
	asked    []string
}

func (f *organizationPoliciesFakeClient) GetPolicy(_ context.Context, args adoorganizationpolicy.GetPolicyArgs) (*adoorganizationpolicy.Policy, error) {
	name := *args.PolicyName
	f.asked = append(f.asked, name)
	if name == f.failOn {
		return nil, errors.New("service says no")
	}
	return f.policies[name], nil
}

func (f *organizationPoliciesFakeClient) GetPolicyInformation(context.Context, adoorganizationpolicy.GetPolicyInformationArgs) (*adoorganizationpolicy.PolicyInformation, error) {
	return nil, errors.New("the data source never reads policy information")
}

func (f *organizationPoliciesFakeClient) UpdatePolicy(context.Context, adoorganizationpolicy.UpdatePolicyArgs) error {
	return errors.New("the data source never writes")
}

func organizationPoliciesValue(text string) *adoorganizationpolicy.PolicyValue {
	v := adoorganizationpolicy.PolicyValue(text)
	return &v
}

func organizationPoliciesString(text string) *string { return &text }
func organizationPoliciesBool(b bool) *bool          { return &b }

func organizationPoliciesRead(t *testing.T, c *client.AggregatedClient, names []string) (*datasource.ReadResponse, datasource.SchemaResponse) {
	t.Helper()
	ctx := context.Background()
	ds := NewOrganizationPoliciesDataSource()
	if c != nil {
		var cResp datasource.ConfigureResponse
		ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: c}, &cResp)
		require.False(t, cResp.Diagnostics.HasError(), "%v", cResp.Diagnostics)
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
	elems := make([]tftypes.Value, 0, len(names))
	for _, n := range names {
		elems = append(elems, tftypes.NewValue(tftypes.String, n))
	}
	vals["policy_names"] = tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, elems)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}}, resp)
	return resp, sResp
}

func TestOrganizationPoliciesDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewOrganizationPoliciesDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_organization_policies", resp.TypeName)
}

func TestOrganizationPoliciesDataSource_ReadsEveryNameOrderedByName(t *testing.T) {
	fake := &organizationPoliciesFakeClient{policies: map[string]*adoorganizationpolicy.Policy{
		"Policy.DisallowSecureShell": {
			Name: organizationPoliciesString("Policy.DisallowSecureShell"), Value: organizationPoliciesValue("false"),
			EffectiveValue: organizationPoliciesValue("false"), IsValueUndefined: organizationPoliciesBool(true),
		},
		"Policy.AllowAnonymousAccess": {
			Name: organizationPoliciesString("Policy.AllowAnonymousAccess"), Value: organizationPoliciesValue("True"),
			EffectiveValue: organizationPoliciesValue("True"),
		},
	}}
	resp, _ := organizationPoliciesRead(t, &client.AggregatedClient{OrganizationPolicyClient: fake, Ctx: context.Background()},
		[]string{"Policy.DisallowSecureShell", "Policy.AllowAnonymousAccess"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.ElementsMatch(t, []string{"Policy.AllowAnonymousAccess", "Policy.DisallowSecureShell"}, fake.asked)

	var id string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, "Policy.AllowAnonymousAccess,Policy.DisallowSecureShell", id)

	var policies []organizationPoliciesEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("policies"), &policies).HasError())
	require.Len(t, policies, 2)
	assert.Equal(t, "Policy.AllowAnonymousAccess", policies[0].Name.ValueString())
	assert.Equal(t, "True", policies[0].Value.ValueString())
	assert.Equal(t, "True", policies[0].EffectiveValue.ValueString())
	assert.False(t, policies[0].IsValueUndefined.ValueBool())
	assert.Equal(t, "Policy.DisallowSecureShell", policies[1].Name.ValueString())
	assert.Equal(t, "false", policies[1].Value.ValueString())
	assert.True(t, policies[1].IsValueUndefined.ValueBool())
}

func TestOrganizationPoliciesDataSource_AnEmptyAnswerKeepsTheNameAsked(t *testing.T) {
	fake := &organizationPoliciesFakeClient{policies: map[string]*adoorganizationpolicy.Policy{"Policy.Unlisted": {}}}
	resp, _ := organizationPoliciesRead(t, &client.AggregatedClient{OrganizationPolicyClient: fake, Ctx: context.Background()}, []string{"Policy.Unlisted"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var policies []organizationPoliciesEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("policies"), &policies).HasError())
	require.Len(t, policies, 1)
	assert.Equal(t, "Policy.Unlisted", policies[0].Name.ValueString())
	assert.Equal(t, "", policies[0].Value.ValueString())
	assert.False(t, policies[0].IsValueUndefined.ValueBool())
}

func TestOrganizationPoliciesDataSource_AFailedReadNamesThePolicy(t *testing.T) {
	fake := &organizationPoliciesFakeClient{policies: map[string]*adoorganizationpolicy.Policy{}, failOn: "Policy.LogAuditEvents"}
	resp, _ := organizationPoliciesRead(t, &client.AggregatedClient{OrganizationPolicyClient: fake, Ctx: context.Background()}, []string{"Policy.LogAuditEvents"})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Policy.LogAuditEvents")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "service says no")
}

func TestOrganizationPoliciesDataSource_UnconfiguredClientIsAnError(t *testing.T) {
	resp, _ := organizationPoliciesRead(t, nil, []string{"Policy.LogAuditEvents"})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not configured")
}

func TestOrganizationPoliciesDataSource_WrongProviderDataTypeIsAnError(t *testing.T) {
	var resp datasource.ConfigureResponse
	NewOrganizationPoliciesDataSource().(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: 42}, &resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestOrganizationPoliciesNamePattern(t *testing.T) {
	for _, ok := range []string{"Policy.DisallowSecureShell", "Policy.AllowAnonymousAccess", "Policy.Some_Name-2"} {
		assert.True(t, organizationPoliciesNamePattern.MatchString(ok), ok)
	}
	for _, bad := range []string{"", "../x", "Policy/Other", "Policy x", "Policy?defaultValue=true", ".Policy", "Policy\n"} {
		assert.False(t, organizationPoliciesNamePattern.MatchString(bad), bad)
	}
}
