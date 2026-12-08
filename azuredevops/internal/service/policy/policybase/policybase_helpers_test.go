//go:build all || policybase

package policybase_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase/policytest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestStaticDefaults(t *testing.T) {
	ctx := context.Background()

	b := &defaults.BoolResponse{}
	policybase.StaticBool(true).DefaultBool(ctx, defaults.BoolRequest{}, b)
	assert.True(t, b.PlanValue.ValueBool())

	i := &defaults.Int64Response{}
	policybase.StaticInt64(720).DefaultInt64(ctx, defaults.Int64Request{}, i)
	assert.EqualValues(t, 720, i.PlanValue.ValueInt64())

	s := &defaults.StringResponse{}
	policybase.StaticString("Exact").DefaultString(ctx, defaults.StringRequest{}, s)
	assert.Equal(t, "Exact", s.PlanValue.ValueString())

	l := &defaults.ListResponse{}
	policybase.EmptyStringList("empty").DefaultList(ctx, defaults.ListRequest{}, l)
	assert.False(t, l.PlanValue.IsNull())
	assert.Empty(t, l.PlanValue.Elements())

	for _, d := range []interface {
		Description(context.Context) string
		MarkdownDescription(context.Context) string
	}{policybase.StaticBool(false), policybase.StaticInt64(1), policybase.StaticString("x"), policybase.EmptyStringList("empty")} {
		assert.NotEmpty(t, d.Description(ctx))
		assert.NotEmpty(t, d.MarkdownDescription(ctx))
	}
}

func TestCommonPlanModifiers(t *testing.T) {
	ctx := context.Background()
	attrs := repositorySpec().ResourceSchema().Attributes
	idModifier := attrs["id"].(rschema.StringAttribute).PlanModifiers[0]
	projectModifier := attrs["project_id"].(rschema.StringAttribute).PlanModifiers[0]

	run := func(m planmodifier.String, plan, state types.String) *planmodifier.StringResponse {
		resp := &planmodifier.StringResponse{PlanValue: plan}
		m.PlanModifyString(ctx, planmodifier.StringRequest{PlanValue: plan, StateValue: state}, resp)
		return resp
	}

	t.Run("id keeps its prior value when unknown", func(t *testing.T) {
		assert.Equal(t, "7", run(idModifier, types.StringUnknown(), types.StringValue("7")).PlanValue.ValueString())
		assert.True(t, run(idModifier, types.StringUnknown(), types.StringNull()).PlanValue.IsUnknown(), "nothing to keep on create")
		assert.Equal(t, "9", run(idModifier, types.StringValue("9"), types.StringValue("7")).PlanValue.ValueString(), "a known value is left alone")
	})

	t.Run("project_id forces replacement when it changes", func(t *testing.T) {
		assert.True(t, run(projectModifier, types.StringValue("b"), types.StringValue("a")).RequiresReplace)
		assert.False(t, run(projectModifier, types.StringValue("a"), types.StringValue("a")).RequiresReplace)
		assert.False(t, run(projectModifier, types.StringValue("a"), types.StringNull()).RequiresReplace, "a create is not a replacement")
	})

	for _, m := range []planmodifier.String{idModifier, projectModifier} {
		assert.NotEmpty(t, m.Description(ctx))
		assert.NotEmpty(t, m.MarkdownDescription(ctx))
	}
}

func TestResourceUpdateTakesTheIDFromStateAndBuildsStateFromTheWriteResponse(t *testing.T) {
	spec := repositorySpec()
	ctx := context.Background()
	c := newMockedClient(t)
	r := policytest.NewResource(spec, c.agg)

	var sent *policy.PolicyConfiguration
	c.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.UpdatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			require.Equal(t, 7, *a.ConfigurationId)
			return apiConfiguration(map[string]interface{}{"limit": float64(5), "names": []interface{}{"a"}, "label": "x"}), nil
		},
	)

	prior := repositoryPlan().With("id", types.StringValue("7"))
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: spec.ResourceSchema()}}
	r.Update(ctx, resource.UpdateRequest{Plan: plan(t, spec, repositoryPlan()), State: tfsdk.State{Schema: spec.ResourceSchema(), Raw: plan(t, spec, prior).Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 7, *sent.Id)

	var revision types.Int64
	require.False(t, resp.State.GetAttribute(ctx, pathRoot("revision"), &revision).HasError())
	assert.EqualValues(t, 3, revision.ValueInt64())
}

func TestResourceUpdateReportsAServiceErrorAndAMissingID(t *testing.T) {
	spec := repositorySpec()
	ctx := context.Background()
	state := func(id types.String) tfsdk.State {
		return tfsdk.State{Schema: spec.ResourceSchema(), Raw: plan(t, spec, repositoryPlan().With("id", id)).Raw}
	}

	c := newMockedClient(t)
	r := policytest.NewResource(spec, c.agg)
	c.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := &resource.UpdateResponse{State: state(types.StringValue("7"))}
	r.Update(ctx, resource.UpdateRequest{Plan: plan(t, spec, repositoryPlan()), State: state(types.StringValue("7"))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error updating test policy", resp.Diagnostics.Errors()[0].Summary())

	// A state without an id cannot be updated, and nothing is sent.
	resp = &resource.UpdateResponse{State: state(types.StringNull())}
	r.Update(ctx, resource.UpdateRequest{Plan: plan(t, spec, repositoryPlan()), State: state(types.StringNull())}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestConfigureRefusesProviderDataOfAnotherType(t *testing.T) {
	ctx := context.Background()
	r := policybase.NewResource(repositorySpec()).(resource.ResourceWithConfigure)
	var rresp resource.ConfigureResponse
	r.Configure(ctx, resource.ConfigureRequest{ProviderData: "not a client"}, &rresp)
	assert.True(t, rresp.Diagnostics.HasError())
	rresp = resource.ConfigureResponse{}
	r.Configure(ctx, resource.ConfigureRequest{}, &rresp)
	assert.False(t, rresp.Diagnostics.HasError(), "before the provider is configured there is no data, which is fine")

	d := policybase.NewDataSource(repositorySpec()).(datasource.DataSourceWithConfigure)
	var dresp datasource.ConfigureResponse
	d.Configure(ctx, datasource.ConfigureRequest{ProviderData: 7}, &dresp)
	assert.True(t, dresp.Diagnostics.HasError())
	dresp = datasource.ConfigureResponse{}
	d.Configure(ctx, datasource.ConfigureRequest{}, &dresp)
	assert.False(t, dresp.Diagnostics.HasError())
}

func TestFieldsRefuseWhatTheyCannotEncodeOrDecode(t *testing.T) {
	spec := repositorySpec()
	spec.Fields = []policybase.Field{{Attr: "when", Key: "when", Schema: rschema.NumberAttribute{Required: true}}}
	_, _, diags := spec.Expand(context.Background(), policybase.Values{
		"project_id": types.StringValue(testProject), "repository_ids": types.ListValueMust(types.StringType, nil),
		"when": types.NumberValue(nil),
	})
	assert.True(t, diags.HasError(), "a kind of attribute the base has no encoder for is reported")
	_, diags = spec.Flatten(context.Background(), nil, apiConfiguration(map[string]interface{}{"when": float64(1)}), testProject)
	assert.True(t, diags.HasError(), "and no decoder")

	nullable := repositorySpec()
	nullable.Fields = []policybase.Field{{Attr: "when", Key: "when", Nullable: true, Schema: rschema.StringAttribute{Optional: true}}}
	_, diags = nullable.Flatten(context.Background(), nil, apiConfiguration(map[string]interface{}{"when": "x"}), testProject)
	assert.True(t, diags.HasError(), "a nullable field must be a bool or an int64")
}

func TestFloatFieldRefusesAValueThatIsNotANumber(t *testing.T) {
	spec := repositorySpec()
	spec.Fields = []policybase.Field{{Attr: "ratio", Key: "ratio", Schema: rschema.Float64Attribute{Required: true}}}
	_, diags := spec.Flatten(context.Background(), nil, apiConfiguration(map[string]interface{}{"ratio": "x"}), testProject)
	assert.True(t, diags.HasError(), "a string is not silently read as 0")
	values, diags := spec.Flatten(context.Background(), nil, apiConfiguration(map[string]interface{}{"ratio": 1.5}), testProject)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, types.Float64Value(1.5), values["ratio"])
}
