//go:build all || organizationpolicy

package organizationpolicy

import (
	"context"
	"errors"
	"fmt"
	"strings"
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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organizationpolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const organizationPolicyTestName = "Policy.AllowAnonymousAccess"

// organizationPolicyFakeClient is an in-memory policy service. staleReads is the
// number of GetPolicy calls that, after a write, still answer the old value.
type organizationPolicyFakeClient struct {
	policy     organizationpolicy.Policy
	known      bool
	info       organizationpolicy.Information
	writes     []bool
	staleReads int
	stale      int
	setErr     error
	getErr     error
	// staleFirstWriteOnly makes only the first write read back stale, so a
	// restore after a failed create can be seen to settle.
	staleFirstWriteOnly bool
	// setErrAfter, when positive, makes every write after that many succeed fail.
	setErrAfter int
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
	if f.stale > 0 {
		f.stale--
		p.Value = !p.Value
		p.EffectiveValue = !p.EffectiveValue
	}
	return &p, nil
}

func (f *organizationPolicyFakeClient) GetPolicyInformation(_ context.Context, name string) (*organizationpolicy.Information, error) {
	info := f.info
	info.Name = name
	return &info, nil
}

func (f *organizationPolicyFakeClient) SetPolicy(_ context.Context, _ string, value bool) error {
	if f.setErr != nil {
		return f.setErr
	}
	if f.setErrAfter > 0 && len(f.writes) >= f.setErrAfter {
		return errors.New("refused after the first write")
	}
	first := len(f.writes) == 0
	f.writes = append(f.writes, value)
	f.policy.Value = value
	f.policy.EffectiveValue = value
	if !f.staleFirstWriteOnly || first {
		f.stale = f.staleReads
	} else {
		f.stale = 0
	}
	return nil
}

type organizationPolicyFakePrivate map[string][]byte

func (p organizationPolicyFakePrivate) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return p[key], nil
}

func (p organizationPolicyFakePrivate) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	p[key] = value
	return nil
}

func organizationPolicyTestResource(fake *organizationPolicyFakeClient) *OrganizationPolicyResource {
	return &OrganizationPolicyResource{
		client:   &client.AggregatedClient{OrgPolicyValuesClient: fake, Ctx: context.Background()},
		converge: organizationPolicyConverge{timeout: 200 * time.Millisecond, interval: time.Millisecond},
	}
}

func organizationPolicyTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	(&OrganizationPolicyResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Empty(t, resp.Schema.ValidateImplementation(context.Background()))
	return resp
}

func organizationPolicyTestModel(name string, value bool) organizationPolicyModel {
	return organizationPolicyModel{
		ID:             types.StringValue(name),
		PolicyName:     types.StringValue(name),
		Value:          types.BoolValue(value),
		EffectiveValue: types.BoolValue(value),
		Description:    types.StringValue("d"),
		MoreInfoLink:   types.StringValue("l"),
	}
}

func organizationPolicyTestState(t *testing.T, model organizationPolicyModel) tfsdk.State {
	t.Helper()
	sr := organizationPolicyTestSchema(t)
	state := tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state
}

func TestOrganizationPolicyResource_CreateWaitsOutStaleReadsAndRecordsThePriorValue(t *testing.T) {
	fake := organizationPolicyFake(false)
	fake.staleReads = 3
	r := organizationPolicyTestResource(fake)
	private := organizationPolicyFakePrivate{}

	plan := organizationPolicyTestModel(organizationPolicyTestName, true)
	got, diags := r.create(context.Background(), fake, plan, private)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, []bool{true}, fake.writes)
	assert.True(t, got.Value.ValueBool(), "state is the written value, not the stale read")
	assert.True(t, got.EffectiveValue.ValueBool())
	assert.Equal(t, "Allow public projects", got.Description.ValueString())
	assert.Equal(t, "https://example.invalid/anon", got.MoreInfoLink.ValueString())
	assert.JSONEq(t, `{"value":false}`, string(private[organizationPolicyPriorKey]))
}

func TestOrganizationPolicyResource_CreateTimesOutWhenTheValueNeverShows(t *testing.T) {
	fake := organizationPolicyFake(false)
	fake.staleReads = 1 << 30
	r := organizationPolicyTestResource(fake)

	_, diags := r.create(context.Background(), fake, organizationPolicyTestModel(organizationPolicyTestName, true), organizationPolicyFakePrivate{})
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "still reads back as false")
}

// A create that wrote the policy but could not see it read back leaves no
// state, so destroy would never put the value back: create does it itself.
func TestOrganizationPolicyResource_CreateThatNeverSeesTheWritePutsThePriorValueBack(t *testing.T) {
	fake := organizationPolicyFake(false)
	fake.staleReads = 1 << 30
	fake.staleFirstWriteOnly = true
	r := organizationPolicyTestResource(fake)
	private := organizationPolicyFakePrivate{}

	_, diags := r.create(context.Background(), fake, organizationPolicyTestModel(organizationPolicyTestName, true), private)
	require.True(t, diags.HasError())
	assert.Equal(t, []bool{true, false}, fake.writes, "the prior value is written back after the failed create")
	assert.False(t, fake.policy.Value)
	assert.Contains(t, diags.Errors()[0].Detail(), "put back to its prior value false")
}

func TestOrganizationPolicyResource_CreateSaysSoWhenThePriorValueCannotBePutBack(t *testing.T) {
	fake := organizationPolicyFake(false)
	fake.staleReads = 1 << 30
	fake.setErrAfter = 1
	r := organizationPolicyTestResource(fake)

	_, diags := r.create(context.Background(), fake, organizationPolicyTestModel(organizationPolicyTestName, true), organizationPolicyFakePrivate{})
	require.True(t, diags.HasError())
	detail := diags.Errors()[0].Detail()
	assert.Contains(t, detail, "still reads back as false")
	assert.Contains(t, detail, "could not be put back to its prior value false")
}

func TestOrganizationPolicyResource_CreateRefusesAPolicyTheServiceDoesNotList(t *testing.T) {
	fake := organizationPolicyFake(false)
	fake.known = false
	r := organizationPolicyTestResource(fake)

	_, diags := r.create(context.Background(), fake, organizationPolicyTestModel(organizationPolicyTestName, true), organizationPolicyFakePrivate{})
	require.True(t, diags.HasError())
	assert.Empty(t, fake.writes, "nothing is written for a policy that cannot be read back")
}

func TestOrganizationPolicyResource_CreateReportsAFailedWrite(t *testing.T) {
	fake := organizationPolicyFake(false)
	fake.setErr = errors.New("refused")
	r := organizationPolicyTestResource(fake)
	private := organizationPolicyFakePrivate{}

	_, diags := r.create(context.Background(), fake, organizationPolicyTestModel(organizationPolicyTestName, true), private)
	require.True(t, diags.HasError())
	assert.Empty(t, private, "no prior value is recorded for a write that did not happen")
}

func TestOrganizationPolicyResource_UpdateWaitsOutStaleReads(t *testing.T) {
	fake := organizationPolicyFake(true)
	fake.staleReads = 2
	r := organizationPolicyTestResource(fake)

	sr := organizationPolicyTestSchema(t)
	plan := organizationPolicyTestModel(organizationPolicyTestName, false)
	planState := organizationPolicyTestState(t, plan)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: sr.Schema, Raw: planState.Raw}}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tfsdk.Plan{Schema: sr.Schema, Raw: planState.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got organizationPolicyModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Value.ValueBool())
	assert.Equal(t, []bool{false}, fake.writes)
}

func TestOrganizationPolicyResource_ReadRefreshesDrift(t *testing.T) {
	fake := organizationPolicyFake(false)
	r := organizationPolicyTestResource(fake)
	state := organizationPolicyTestState(t, organizationPolicyTestModel(organizationPolicyTestName, true))

	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got organizationPolicyModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Value.ValueBool(), "a value changed outside Terraform shows on refresh")
}

func TestOrganizationPolicyResource_ReadErrorsAreReportedNotTreatedAsGone(t *testing.T) {
	for name, mutate := range map[string]func(*organizationPolicyFakeClient){
		"service error": func(f *organizationPolicyFakeClient) { f.getErr = errors.New("boom") },
		"not listed":    func(f *organizationPolicyFakeClient) { f.known = false },
	} {
		t.Run(name, func(t *testing.T) {
			fake := organizationPolicyFake(true)
			mutate(fake)
			r := organizationPolicyTestResource(fake)
			state := organizationPolicyTestState(t, organizationPolicyTestModel(organizationPolicyTestName, true))

			resp := &resource.ReadResponse{State: state}
			r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
			assert.True(t, resp.Diagnostics.HasError())
			assert.False(t, resp.State.Raw.IsNull(), "the resource is not dropped on an error")
		})
	}
}

func TestOrganizationPolicyResource_DeleteRestoresThePriorValue(t *testing.T) {
	fake := organizationPolicyFake(true)
	fake.staleReads = 2
	r := organizationPolicyTestResource(fake)
	private := organizationPolicyFakePrivate{organizationPolicyPriorKey: []byte(`{"value":false}`)}

	diags := r.restore(context.Background(), fake, organizationPolicyTestName, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, []bool{false}, fake.writes)
	assert.False(t, fake.policy.Value)
}

func TestOrganizationPolicyResource_DeleteWithoutARecordWritesNothing(t *testing.T) {
	fake := organizationPolicyFake(true)
	r := organizationPolicyTestResource(fake)

	diags := r.restore(context.Background(), fake, organizationPolicyTestName, organizationPolicyFakePrivate{})
	require.False(t, diags.HasError(), "%v", diags)
	assert.Empty(t, fake.writes, "an imported policy is left as it is")

	state := organizationPolicyTestState(t, organizationPolicyTestModel(organizationPolicyTestName, true))
	resp := &resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, fake.writes)
}

func TestOrganizationPolicyResource_DeleteReportsAFailedRestoreAndABadRecord(t *testing.T) {
	fake := organizationPolicyFake(true)
	fake.setErr = errors.New("refused")
	r := organizationPolicyTestResource(fake)
	diags := r.restore(context.Background(), fake, organizationPolicyTestName, organizationPolicyFakePrivate{organizationPolicyPriorKey: []byte(`{"value":false}`)})
	assert.True(t, diags.HasError())

	diags = r.restore(context.Background(), fake, organizationPolicyTestName, organizationPolicyFakePrivate{organizationPolicyPriorKey: []byte(`not json`)})
	assert.True(t, diags.HasError())
}

func TestOrganizationPolicyResource_ImportStateTakesThePolicyName(t *testing.T) {
	r := organizationPolicyTestResource(organizationPolicyFake(true))
	sr := organizationPolicyTestSchema(t)
	empty := tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}

	resp := &resource.ImportStateResponse{State: empty}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: organizationPolicyTestName}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var name string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("policy_name"), &name).HasError())
	assert.Equal(t, organizationPolicyTestName, name)

	bad := &resource.ImportStateResponse{State: empty}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "not a policy"}, bad)
	assert.True(t, bad.Diagnostics.HasError())
}

func TestOrganizationPolicyNamePattern(t *testing.T) {
	for _, ok := range []string{"Policy.AllowAnonymousAccess", "Policy.LogAuditEvents", "Policy.DisallowSecureShell"} {
		assert.True(t, organizationPolicyNamePattern.MatchString(ok), ok)
	}
	for _, bad := range []string{"", "AllowAnonymousAccess", "Policy.", "Policy.A B", "policy.AllowAnonymousAccess", "Policy.A/../B"} {
		assert.False(t, organizationPolicyNamePattern.MatchString(bad), bad)
	}
}

// The description says first that the policy is adopted on create and that the
// recorded value is written back on destroy (AGENTS.md rule 6).
func TestOrganizationPolicyResource_DescriptionStartsWithAdoptAndRestore(t *testing.T) {
	sr := organizationPolicyTestSchema(t)
	sentences := strings.SplitAfter(sr.Schema.Description, ". ")
	require.GreaterOrEqual(t, len(sentences), 2)
	firstTwo := strings.ToLower(sentences[0] + sentences[1])
	assert.Contains(t, firstTwo, "records the value")
	assert.Contains(t, firstTwo, "writes that value back")
}

func TestOrganizationPolicyResource_SchemaShape(t *testing.T) {
	sr := organizationPolicyTestSchema(t)
	attrs := sr.Schema.Attributes
	assert.True(t, attrs["policy_name"].IsRequired())
	assert.True(t, attrs["value"].IsRequired())
	for _, name := range []string{"id", "effective_value", "description", "more_info_link"} {
		assert.True(t, attrs[name].IsComputed(), name)
		assert.False(t, attrs[name].IsRequired() || attrs[name].IsOptional(), name)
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
