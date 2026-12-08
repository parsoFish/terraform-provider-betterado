//go:build all || organizationpolicy

package organizationpolicy

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organizationpolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const organizationPolicyTestName = "Policy.AllowAnonymousAccess"

// organizationPolicyFakeClient is an in-memory policy service.
type organizationPolicyFakeClient struct {
	policy organizationpolicy.Policy
	known  bool
	info   organizationpolicy.Information
	getErr error
}

func organizationPolicyFake(value bool) *organizationPolicyFakeClient {
	return &organizationPolicyFakeClient{
		known:  true,
		policy: organizationpolicy.Policy{Name: organizationPolicyTestName, Value: value, EffectiveValue: value},
		info:   organizationpolicy.Information{Name: organizationPolicyTestName, Description: "Allow public projects", MoreInfoLink: "https://example.invalid/anon"},
	}
}

func (f *organizationPolicyFakeClient) GetPolicy(_ context.Context, name string) (*organizationpolicy.Policy, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	if !f.known || name != organizationPolicyTestName {
		return nil, fmt.Errorf("%w: %q", organizationpolicy.ErrPolicyNotListed, name)
	}
	p := f.policy
	return &p, nil
}

func (f *organizationPolicyFakeClient) GetPolicyInformation(_ context.Context, name string) (*organizationpolicy.Information, error) {
	info := f.info
	info.Name = name
	return &info, nil
}

func TestOrganizationPolicyNamePattern(t *testing.T) {
	for _, ok := range []string{"Policy.AllowAnonymousAccess", "Policy.LogAuditEvents", "Policy.DisallowSecureShell"} {
		assert.True(t, organizationPolicyNamePattern.MatchString(ok), ok)
	}
	for _, bad := range []string{"", "AllowAnonymousAccess", "Policy.", "Policy.A B", "policy.AllowAnonymousAccess", "Policy.A/../B"} {
		assert.False(t, organizationPolicyNamePattern.MatchString(bad), bad)
	}
}

func organizationPolicyDataRead(t *testing.T, c *client.AggregatedClient, name string) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := NewOrganizationPolicyDataSource()
	ds.(*OrganizationPolicyDataSource).client = c
	var sResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "%v", sResp.Diagnostics)
	require.Empty(t, sResp.Schema.ValidateImplementation(ctx))
	typ := sResp.Schema.Type().TerraformType(ctx)
	vals := map[string]tftypes.Value{}
	for attrName, at := range typ.(tftypes.Object).AttributeTypes {
		vals[attrName] = tftypes.NewValue(at, nil)
	}
	vals["policy_name"] = tftypes.NewValue(tftypes.String, name)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}}, resp)
	return resp
}

func TestOrganizationPolicyDataSource_ReadsValueAndDescription(t *testing.T) {
	fake := organizationPolicyFake(true)
	fake.policy.EffectiveValue = false
	fake.policy.IsValueUndefined = true
	resp := organizationPolicyDataRead(t, &client.AggregatedClient{OrgPolicyValuesClient: fake, Ctx: context.Background()}, organizationPolicyTestName)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got organizationPolicyDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, organizationPolicyTestName, got.ID.ValueString())
	assert.True(t, got.Value.ValueBool())
	assert.False(t, got.EffectiveValue.ValueBool())
	assert.True(t, got.IsValueUndefined.ValueBool())
	assert.Equal(t, "Allow public projects", got.Description.ValueString())
	assert.Equal(t, "https://example.invalid/anon", got.MoreInfoLink.ValueString())
}

func TestOrganizationPolicyDataSource_Errors(t *testing.T) {
	fake := organizationPolicyFake(true)
	fake.known = false
	resp := organizationPolicyDataRead(t, &client.AggregatedClient{OrgPolicyValuesClient: fake, Ctx: context.Background()}, organizationPolicyTestName)
	assert.True(t, resp.Diagnostics.HasError(), "a policy the service does not list is an error")

	resp = organizationPolicyDataRead(t, &client.AggregatedClient{Ctx: context.Background()}, organizationPolicyTestName)
	assert.True(t, resp.Diagnostics.HasError(), "an unconfigured provider is an error")
}
