//go:build all || tenantpolicy

package tenantpolicy

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/tenantpolicyvalues"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const tenantPolicyValueTestName = "Policy.AllowOrgAccessOutsideTenant"

// tenantPolicyValueFake is an in-memory tenant policy service. set false is a
// tenant with no value.
type tenantPolicyValueFake struct {
	set    bool
	value  bool
	getErr error
}

func tenantPolicyValueFakeWith(value bool) *tenantPolicyValueFake {
	return &tenantPolicyValueFake{set: true, value: value}
}

func (f *tenantPolicyValueFake) GetPolicy(_ context.Context, name string) (*tenantpolicyvalues.Policy, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	if !f.set {
		return nil, nil
	}
	return &tenantpolicyvalues.Policy{Name: name, Value: f.value}, nil
}

func TestTenantPolicyValueNamePattern(t *testing.T) {
	for _, ok := range []string{"Policy.AllowOrgAccessOutsideTenant", "Policy.X1"} {
		assert.True(t, tenantPolicyValueNamePattern.MatchString(ok), ok)
	}
	for _, bad := range []string{"", "AllowOrgAccessOutsideTenant", "Policy.", "Policy.a b", "policy.X"} {
		assert.False(t, tenantPolicyValueNamePattern.MatchString(bad), bad)
	}
}

func TestTenantPolicyValueClient_RequiresAConfiguredProvider(t *testing.T) {
	_, err := tenantPolicyValueClient(nil)
	require.Error(t, err)
	_, err = tenantPolicyValueClient(&client.AggregatedClient{})
	require.Error(t, err)
}

func tenantPolicyValueDataRead(t *testing.T, c *client.AggregatedClient, name string) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := NewTenantPolicyDataSource()
	ds.(*TenantPolicyDataSource).client = c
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

func TestTenantPolicyDataSource_ReadsAValueAndANullPolicy(t *testing.T) {
	resp := tenantPolicyValueDataRead(t, &client.AggregatedClient{TenantPolicyValuesClient: tenantPolicyValueFakeWith(true), Ctx: context.Background()}, tenantPolicyValueTestName)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got tenantPolicyValueDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, tenantPolicyValueTestName, got.ID.ValueString())
	assert.True(t, got.IsSet.ValueBool())
	assert.True(t, got.Value.ValueBool())

	resp = tenantPolicyValueDataRead(t, &client.AggregatedClient{TenantPolicyValuesClient: &tenantPolicyValueFake{}, Ctx: context.Background()}, tenantPolicyValueTestName)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.IsSet.ValueBool(), "a tenant with no value for the policy is reported, not an error")
	assert.True(t, got.Value.IsNull())
}

func TestTenantPolicyDataSource_Errors(t *testing.T) {
	fake := tenantPolicyValueFakeWith(true)
	fake.getErr = errors.New("boom")
	resp := tenantPolicyValueDataRead(t, &client.AggregatedClient{TenantPolicyValuesClient: fake, Ctx: context.Background()}, tenantPolicyValueTestName)
	assert.True(t, resp.Diagnostics.HasError(), "a failed read is an error")

	resp = tenantPolicyValueDataRead(t, &client.AggregatedClient{Ctx: context.Background()}, tenantPolicyValueTestName)
	assert.True(t, resp.Diagnostics.HasError(), "an unconfigured provider is an error")
}
