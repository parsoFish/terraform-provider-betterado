//go:build all || tenantpolicy

package tenantpolicy

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/tenantpolicyvalues"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const tenantPolicyValueTestName = "Policy.AllowOrgAccessOutsideTenant"

// tenantPolicyValueFake is an in-memory tenant policy service. set false is a
// tenant with no value. staleReads is the number of GetPolicy calls that, after
// a write, still answer what was there before.
type tenantPolicyValueFake struct {
	set        bool
	value      bool
	writes     []bool
	staleReads int
	stale      int
	oldSet     bool
	oldValue   bool
	setErr     error
	getErr     error
}

func tenantPolicyValueFakeWith(value bool) *tenantPolicyValueFake {
	return &tenantPolicyValueFake{set: true, value: value}
}

func (f *tenantPolicyValueFake) GetPolicy(_ context.Context, name string) (*tenantpolicyvalues.Policy, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	set, value := f.set, f.value
	if f.stale > 0 {
		f.stale--
		set, value = f.oldSet, f.oldValue
	}
	if !set {
		return nil, nil
	}
	return &tenantpolicyvalues.Policy{Name: name, Value: value}, nil
}

func (f *tenantPolicyValueFake) SetPolicy(_ context.Context, _ string, value bool) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.writes = append(f.writes, value)
	f.oldSet, f.oldValue = f.set, f.value
	f.set, f.value = true, value
	f.stale = f.staleReads
	return nil
}

type tenantPolicyValueFakePrivate map[string][]byte

func (p tenantPolicyValueFakePrivate) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return p[key], nil
}

func (p tenantPolicyValueFakePrivate) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	p[key] = value
	return nil
}

func tenantPolicyValueTestResource(fake *tenantPolicyValueFake) *TenantPolicyResource {
	return &TenantPolicyResource{
		client:   &client.AggregatedClient{TenantPolicyValuesClient: fake, Ctx: context.Background()},
		converge: tenantPolicyValueConverge{timeout: 200 * time.Millisecond, interval: time.Millisecond},
	}
}

func tenantPolicyValueTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	(&TenantPolicyResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Empty(t, resp.Schema.ValidateImplementation(context.Background()))
	return resp
}

func tenantPolicyValueTestModel(value bool) tenantPolicyValueModel {
	return tenantPolicyValueModel{
		ID:         types.StringValue(tenantPolicyValueTestName),
		PolicyName: types.StringValue(tenantPolicyValueTestName),
		Value:      types.BoolValue(value),
	}
}

func tenantPolicyValueTestState(t *testing.T, model tenantPolicyValueModel) tfsdk.State {
	t.Helper()
	sr := tenantPolicyValueTestSchema(t)
	state := tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state
}

func TestTenantPolicyResource_CreateWaitsOutStaleReadsAndRecordsThePriorValue(t *testing.T) {
	fake := tenantPolicyValueFakeWith(false)
	fake.staleReads = 3
	r := tenantPolicyValueTestResource(fake)
	private := tenantPolicyValueFakePrivate{}

	got, diags := r.create(context.Background(), fake, tenantPolicyValueTestModel(true), private)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, []bool{true}, fake.writes)
	assert.True(t, got.Value.ValueBool(), "state is the written value, not the stale read")
	assert.JSONEq(t, `{"set":true,"value":false}`, string(private[tenantPolicyValuePriorKey]))
}

func TestTenantPolicyResource_CreateOnAPolicyWithNoValue(t *testing.T) {
	fake := &tenantPolicyValueFake{}
	fake.staleReads = 2
	r := tenantPolicyValueTestResource(fake)
	private := tenantPolicyValueFakePrivate{}

	got, diags := r.create(context.Background(), fake, tenantPolicyValueTestModel(true), private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.True(t, got.Value.ValueBool())
	assert.JSONEq(t, `{"set":false,"value":false}`, string(private[tenantPolicyValuePriorKey]))
}

func TestTenantPolicyResource_CreateTimesOutWhenTheValueNeverShows(t *testing.T) {
	fake := tenantPolicyValueFakeWith(false)
	fake.staleReads = 1 << 30
	r := tenantPolicyValueTestResource(fake)

	_, diags := r.create(context.Background(), fake, tenantPolicyValueTestModel(true), tenantPolicyValueFakePrivate{})
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "still reads back as false")
}

func TestTenantPolicyResource_CreateTimesOutWhenTheValueNeverAppears(t *testing.T) {
	fake := &tenantPolicyValueFake{}
	fake.staleReads = 1 << 30
	r := tenantPolicyValueTestResource(fake)

	_, diags := r.create(context.Background(), fake, tenantPolicyValueTestModel(true), tenantPolicyValueFakePrivate{})
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "still reads back as no value")
}

func TestTenantPolicyResource_CreateStopsWhenTheContextEnds(t *testing.T) {
	fake := tenantPolicyValueFakeWith(false)
	fake.staleReads = 1 << 30
	r := tenantPolicyValueTestResource(fake)
	r.converge = tenantPolicyValueConverge{timeout: time.Minute, interval: time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	_, diags := r.create(ctx, fake, tenantPolicyValueTestModel(true), tenantPolicyValueFakePrivate{})
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "deadline exceeded")
}

func TestTenantPolicyResource_CreateReportsAFailedReadAndAFailedWrite(t *testing.T) {
	fake := tenantPolicyValueFakeWith(false)
	fake.getErr = errors.New("unreadable")
	r := tenantPolicyValueTestResource(fake)
	_, diags := r.create(context.Background(), fake, tenantPolicyValueTestModel(true), tenantPolicyValueFakePrivate{})
	require.True(t, diags.HasError())
	assert.Empty(t, fake.writes, "nothing is written for a policy that cannot be read")

	fake = tenantPolicyValueFakeWith(false)
	fake.setErr = errors.New("needs a tenant administrator")
	r = tenantPolicyValueTestResource(fake)
	private := tenantPolicyValueFakePrivate{}
	_, diags = r.create(context.Background(), fake, tenantPolicyValueTestModel(true), private)
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "needs a tenant administrator")
	assert.Empty(t, private, "no prior value is recorded for a write that did not happen")
}

func TestTenantPolicyResource_UpdateWaitsOutStaleReads(t *testing.T) {
	fake := tenantPolicyValueFakeWith(true)
	fake.staleReads = 2
	r := tenantPolicyValueTestResource(fake)

	sr := tenantPolicyValueTestSchema(t)
	planState := tenantPolicyValueTestState(t, tenantPolicyValueTestModel(false))
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: sr.Schema, Raw: planState.Raw}}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tfsdk.Plan{Schema: sr.Schema, Raw: planState.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got tenantPolicyValueModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Value.ValueBool())
	assert.Equal(t, []bool{false}, fake.writes)
}

func TestTenantPolicyResource_ReadRefreshesDriftAndDropsAClearedPolicy(t *testing.T) {
	fake := tenantPolicyValueFakeWith(false)
	r := tenantPolicyValueTestResource(fake)
	state := tenantPolicyValueTestState(t, tenantPolicyValueTestModel(true))

	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got tenantPolicyValueModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Value.ValueBool(), "a value changed outside Terraform shows on refresh")

	cleared := &tenantPolicyValueFake{}
	r = tenantPolicyValueTestResource(cleared)
	state = tenantPolicyValueTestState(t, tenantPolicyValueTestModel(true))
	resp = &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a policy with no value is gone from the tenant")
}

func TestTenantPolicyResource_ReadErrorIsReportedNotTreatedAsGone(t *testing.T) {
	fake := tenantPolicyValueFakeWith(true)
	fake.getErr = errors.New("boom")
	r := tenantPolicyValueTestResource(fake)
	state := tenantPolicyValueTestState(t, tenantPolicyValueTestModel(true))

	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "the resource is not dropped on an error")
}

func TestTenantPolicyResource_DeleteRestoresThePriorValue(t *testing.T) {
	fake := tenantPolicyValueFakeWith(true)
	fake.staleReads = 2
	r := tenantPolicyValueTestResource(fake)
	private := tenantPolicyValueFakePrivate{tenantPolicyValuePriorKey: []byte(`{"set":true,"value":false}`)}

	diags := r.restore(context.Background(), fake, tenantPolicyValueTestName, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, []bool{false}, fake.writes)
	assert.False(t, fake.value)
}

func TestTenantPolicyResource_DeleteOfAPolicyThatHadNoValueWarns(t *testing.T) {
	fake := tenantPolicyValueFakeWith(true)
	r := tenantPolicyValueTestResource(fake)
	private := tenantPolicyValueFakePrivate{tenantPolicyValuePriorKey: []byte(`{"set":false,"value":false}`)}

	diags := r.restore(context.Background(), fake, tenantPolicyValueTestName, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, 1, diags.WarningsCount(), "the value that cannot be unset is reported")
	assert.Empty(t, fake.writes)
}

func TestTenantPolicyResource_DeleteWithoutARecordWritesNothing(t *testing.T) {
	fake := tenantPolicyValueFakeWith(true)
	r := tenantPolicyValueTestResource(fake)

	diags := r.restore(context.Background(), fake, tenantPolicyValueTestName, tenantPolicyValueFakePrivate{})
	require.False(t, diags.HasError(), "%v", diags)
	assert.Empty(t, fake.writes, "an imported policy is left as it is")

	state := tenantPolicyValueTestState(t, tenantPolicyValueTestModel(true))
	resp := &resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, fake.writes)
}

func TestTenantPolicyResource_DeleteReportsAFailedRestoreAndABadRecord(t *testing.T) {
	fake := tenantPolicyValueFakeWith(true)
	fake.setErr = errors.New("refused")
	r := tenantPolicyValueTestResource(fake)
	prior := tenantPolicyValueFakePrivate{tenantPolicyValuePriorKey: []byte(`{"set":true,"value":false}`)}
	assert.True(t, r.restore(context.Background(), fake, tenantPolicyValueTestName, prior).HasError())

	bad := tenantPolicyValueFakePrivate{tenantPolicyValuePriorKey: []byte(`not json`)}
	assert.True(t, r.restore(context.Background(), fake, tenantPolicyValueTestName, bad).HasError())

	stuck := tenantPolicyValueFakeWith(true)
	stuck.staleReads = 1 << 30
	r = tenantPolicyValueTestResource(stuck)
	assert.True(t, r.restore(context.Background(), stuck, tenantPolicyValueTestName, prior).HasError(), "a restore that never reads back is an error")
}

func TestTenantPolicyResource_ImportStateTakesThePolicyName(t *testing.T) {
	r := tenantPolicyValueTestResource(tenantPolicyValueFakeWith(true))
	sr := tenantPolicyValueTestSchema(t)
	empty := tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}

	resp := &resource.ImportStateResponse{State: empty}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: tenantPolicyValueTestName}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var name string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("policy_name"), &name).HasError())
	assert.Equal(t, tenantPolicyValueTestName, name)

	bad := &resource.ImportStateResponse{State: empty}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "not a policy"}, bad)
	assert.True(t, bad.Diagnostics.HasError())
}

func TestTenantPolicyValueNamePattern(t *testing.T) {
	for _, ok := range []string{"Policy.AllowOrgAccessOutsideTenant", "Policy.DisallowAadGuestUserAccess"} {
		assert.True(t, tenantPolicyValueNamePattern.MatchString(ok), ok)
	}
	for _, bad := range []string{"", "AllowOrgAccess", "Policy.", "Policy.A B", "policy.Allow", "Policy.A/../B"} {
		assert.False(t, tenantPolicyValueNamePattern.MatchString(bad), bad)
	}
}

func TestTenantPolicyResource_SchemaShapeAndUnconfiguredProvider(t *testing.T) {
	sr := tenantPolicyValueTestSchema(t)
	attrs := sr.Schema.Attributes
	assert.True(t, attrs["policy_name"].IsRequired())
	assert.True(t, attrs["value"].IsRequired())
	assert.True(t, attrs["id"].IsComputed())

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
