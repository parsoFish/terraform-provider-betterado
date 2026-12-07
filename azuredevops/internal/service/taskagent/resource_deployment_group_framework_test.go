//go:build all || deployment_group

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	deploymentGroupTestProjectID = uuid.MustParse("44444444-4444-4444-4444-444444444444")
	deploymentGroupTestPoolScope = uuid.MustParse("55555555-5555-5555-5555-555555555555")
)

const deploymentGroupTestID = 91

// ── fixtures ──────────────────────────────────────────────────────────────────

func deploymentGroupResourceSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewDeploymentGroupResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func deploymentGroupNullModel() deploymentGroupModel {
	return deploymentGroupModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), Name: types.StringNull(),
		Description: types.StringNull(), PoolID: types.Int64Null(), MachineCount: types.Int64Null(),
		MachineTags: types.SetNull(types.StringType), ProjectName: types.StringNull(),
		PoolName: types.StringNull(), PoolIsHosted: types.BoolNull(), PoolIsLegacy: types.BoolNull(),
		PoolType: types.StringNull(), PoolOptions: types.StringNull(), PoolScope: types.StringNull(),
		PoolSize: types.Int64Null(),
	}
}

// deploymentGroupUnknownPlan is a create plan: the configured values are known and
// every computed one is unknown.
func deploymentGroupUnknownPlan(name, description string) deploymentGroupModel {
	m := deploymentGroupNullModel()
	m.ID = types.StringUnknown()
	m.ProjectID = types.StringValue(deploymentGroupTestProjectID.String())
	m.Name = types.StringValue(name)
	m.Description = types.StringValue(description)
	m.PoolID = types.Int64Unknown()
	m.MachineCount = types.Int64Unknown()
	m.MachineTags = types.SetUnknown(types.StringType)
	m.ProjectName = types.StringUnknown()
	m.PoolName, m.PoolType = types.StringUnknown(), types.StringUnknown()
	m.PoolOptions, m.PoolScope = types.StringUnknown(), types.StringUnknown()
	m.PoolIsHosted, m.PoolIsLegacy = types.BoolUnknown(), types.BoolUnknown()
	m.PoolSize = types.Int64Unknown()
	return m
}

func deploymentGroupRaw(t *testing.T, m deploymentGroupModel) tftypes.Value {
	t.Helper()
	s := deploymentGroupResourceSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func deploymentGroupNullRaw(t *testing.T) tftypes.Value {
	s := deploymentGroupResourceSchema(t).Schema
	return tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
}

func newDeploymentGroupTestResource(t *testing.T) (*DeploymentGroupResource, *azdosdkmocks.MockTaskagentClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
	return &DeploymentGroupResource{
		client:         &client.AggregatedClient{TaskAgentClient: agent, Ctx: context.Background()},
		settleInterval: time.Millisecond,
		settleTimeout:  250 * time.Millisecond,
	}, agent
}

func deploymentGroupAPI(name, description string, tags ...string) *taskagent.DeploymentGroup {
	id := deploymentGroupTestID
	poolID := 14
	poolType := taskagent.TaskAgentPoolTypeValues.Deployment
	options := taskagent.TaskAgentPoolOptionsValues.None
	dg := &taskagent.DeploymentGroup{
		Id:           &id,
		Name:         converter.String(name),
		Description:  converter.String(description),
		MachineCount: converter.Int(2),
		Project:      &taskagent.ProjectReference{Id: &deploymentGroupTestProjectID, Name: converter.String("Contoso Web")},
		Pool: &taskagent.TaskAgentPoolReference{
			Id: &poolID, Name: converter.String("pool-" + name), IsHosted: converter.Bool(false),
			IsLegacy: converter.Bool(false), PoolType: &poolType, Options: &options,
			Scope: &deploymentGroupTestPoolScope, Size: converter.Int(4),
		},
	}
	if len(tags) > 0 {
		dg.MachineTags = &tags
	}
	return dg
}

func deploymentGroupNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
}

func runDeploymentGroupCreate(t *testing.T, r *DeploymentGroupResource, plan deploymentGroupModel) (*resource.CreateResponse, deploymentGroupModel) {
	t.Helper()
	s := deploymentGroupResourceSchema(t).Schema
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: deploymentGroupNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{
		Plan: tfsdk.Plan{Schema: s, Raw: deploymentGroupRaw(t, plan)},
	}, resp)
	var state deploymentGroupModel
	if !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
	}
	return resp, state
}

func deploymentGroupStateModel(name, description string) deploymentGroupModel {
	m := deploymentGroupNullModel()
	m.ID = types.StringValue("91")
	m.ProjectID = types.StringValue(deploymentGroupTestProjectID.String())
	m.Name = types.StringValue(name)
	m.Description = types.StringValue(description)
	m.PoolID = types.Int64Value(14)
	m.MachineCount = types.Int64Value(2)
	m.MachineTags = types.SetValueMust(types.StringType, []attr.Value{})
	m.ProjectName = types.StringValue("Contoso Web")
	return m
}

// ── schema and validators ─────────────────────────────────────────────────────

func TestDeploymentGroupResource_Schema_NewAttributesAreComputedOnly(t *testing.T) {
	attrs := deploymentGroupResourceSchema(t).Schema.Attributes
	for _, name := range []string{
		"machine_tags", "project_name", "pool_name", "pool_is_hosted", "pool_is_legacy",
		"pool_type", "pool_options", "pool_scope", "pool_size",
	} {
		a, ok := attrs[name]
		require.True(t, ok, "attribute %q must exist", name)
		assert.True(t, a.IsComputed(), "%q must be Computed", name)
		assert.False(t, a.IsOptional(), "%q must not be Optional", name)
		assert.False(t, a.IsRequired(), "%q must not be Required", name)
	}
}

func deploymentGroupStringValidatorErrors(t *testing.T, attrName, value string) int {
	t.Helper()
	a, ok := deploymentGroupResourceSchema(t).Schema.Attributes[attrName].(rschema.StringAttribute)
	require.True(t, ok)
	require.NotEmpty(t, a.Validators, "%s must carry a validator", attrName)
	count := 0
	for _, v := range a.Validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		count += len(resp.Diagnostics.Errors())
	}
	return count
}

func TestDeploymentGroupResource_ProjectID_MustBeUUID(t *testing.T) {
	assert.Zero(t, deploymentGroupStringValidatorErrors(t, "project_id", deploymentGroupTestProjectID.String()))
	for _, bad := range []string{"", "Contoso Web", "not-a-uuid", "4444444444444444444444444444444444"} {
		assert.NotZero(t, deploymentGroupStringValidatorErrors(t, "project_id", bad), "%q must be rejected", bad)
	}
}

func TestDeploymentGroupResource_Name_MustNotBeBlank(t *testing.T) {
	assert.Zero(t, deploymentGroupStringValidatorErrors(t, "name", "web servers"))
	for _, bad := range []string{"", "   ", "\t\n"} {
		assert.NotZero(t, deploymentGroupStringValidatorErrors(t, "name", bad), "%q must be rejected", bad)
	}
}

// ── flattening ────────────────────────────────────────────────────────────────

func TestApplyDeploymentGroup_ExposesTagsPoolAndProject(t *testing.T) {
	m := deploymentGroupNullModel()
	diags := applyDeploymentGroup(&m, deploymentGroupAPI("g", "d", "web", "db"))
	require.False(t, diags.HasError(), "%v", diags)

	assert.ElementsMatch(t, []attr.Value{types.StringValue("web"), types.StringValue("db")}, m.MachineTags.Elements())
	assert.Equal(t, "Contoso Web", m.ProjectName.ValueString())
	assert.Equal(t, int64(14), m.PoolID.ValueInt64())
	assert.Equal(t, "pool-g", m.PoolName.ValueString())
	assert.False(t, m.PoolIsHosted.IsNull())
	assert.False(t, m.PoolIsHosted.ValueBool())
	assert.False(t, m.PoolIsLegacy.IsNull())
	assert.Equal(t, "deployment", m.PoolType.ValueString())
	assert.Equal(t, "none", m.PoolOptions.ValueString())
	assert.Equal(t, deploymentGroupTestPoolScope.String(), m.PoolScope.ValueString())
	assert.Equal(t, int64(4), m.PoolSize.ValueInt64())
	assert.Equal(t, int64(2), m.MachineCount.ValueInt64())
}

func TestApplyDeploymentGroup_NoTagsIsAnEmptyKnownSet(t *testing.T) {
	m := deploymentGroupNullModel()
	require.False(t, applyDeploymentGroup(&m, deploymentGroupAPI("g", "d")).HasError())
	assert.False(t, m.MachineTags.IsNull())
	assert.False(t, m.MachineTags.IsUnknown())
	assert.Empty(t, m.MachineTags.Elements())
}

func TestApplyDeploymentGroup_BareGroupIsFullyKnown(t *testing.T) {
	m := deploymentGroupUnknownPlan("g", "d")
	require.False(t, applyDeploymentGroup(&m, &taskagent.DeploymentGroup{Id: converter.Int(1)}).HasError())
	assert.False(t, m.MachineTags.IsUnknown())
	assert.True(t, m.ProjectName.IsNull() && m.PoolName.IsNull() && m.PoolScope.IsNull() && m.PoolSize.IsNull())
	assert.Equal(t, int64(0), m.PoolID.ValueInt64(), "no pool reads as pool_id 0, as before")
}

// ── Create ────────────────────────────────────────────────────────────────────

func TestDeploymentGroupResource_Create_PopulatesNewComputedAttributes(t *testing.T) {
	r, agent := newDeploymentGroupTestResource(t)
	var gotAdd taskagent.AddDeploymentGroupArgs
	agent.EXPECT().AddDeploymentGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.AddDeploymentGroupArgs) (*taskagent.DeploymentGroup, error) {
			gotAdd = a
			return deploymentGroupAPI("g", "d"), nil
		},
	).Times(1)
	var gotGet taskagent.GetDeploymentGroupArgs
	agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.GetDeploymentGroupArgs) (*taskagent.DeploymentGroup, error) {
			gotGet = a
			return deploymentGroupAPI("g", "d", "web"), nil
		},
	).Times(1)

	resp, state := runDeploymentGroupCreate(t, r, deploymentGroupUnknownPlan("g", "d"))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "g", *gotAdd.DeploymentGroup.Name)
	require.NotNil(t, gotGet.Expand, "the read must ask for the target tags")
	assert.Equal(t, taskagent.DeploymentGroupExpandsValues.Tags, *gotGet.Expand)
	assert.Equal(t, "91", state.ID.ValueString())
	assert.Equal(t, []attr.Value{types.StringValue("web")}, state.MachineTags.Elements())
	assert.Equal(t, "pool-g", state.PoolName.ValueString())
	assert.Equal(t, "Contoso Web", state.ProjectName.ValueString())
	assert.Equal(t, int64(4), state.PoolSize.ValueInt64())
}

func TestDeploymentGroupResource_Create_WaitsForAStaleRead(t *testing.T) {
	r, agent := newDeploymentGroupTestResource(t)
	agent.EXPECT().AddDeploymentGroup(gomock.Any(), gomock.Any()).Return(deploymentGroupAPI("g", "d"), nil)
	// The service first does not know the group, then serves a stale description.
	gomock.InOrder(
		agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).Return(nil, deploymentGroupNotFound()),
		agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).Return(deploymentGroupAPI("g", "stale"), nil),
		agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).Return(deploymentGroupAPI("g", "d", "web"), nil),
	)

	resp, state := runDeploymentGroupCreate(t, r, deploymentGroupUnknownPlan("g", "d"))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "d", state.Description.ValueString())
	assert.Equal(t, []attr.Value{types.StringValue("web")}, state.MachineTags.Elements())
}

func TestDeploymentGroupResource_Create_NeverSettling_ErrorsButKeepsTheGroupTracked(t *testing.T) {
	r, agent := newDeploymentGroupTestResource(t)
	agent.EXPECT().AddDeploymentGroup(gomock.Any(), gomock.Any()).Return(deploymentGroupAPI("g", "d"), nil)
	agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).Return(nil, deploymentGroupNotFound()).AnyTimes()

	resp, state := runDeploymentGroupCreate(t, r, deploymentGroupUnknownPlan("g", "d"))

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not visible yet")
	assert.Equal(t, "91", state.ID.ValueString(), "the created group must stay in state so it is not orphaned")
}

func TestDeploymentGroupResource_Create_ReadErrorIsNotTreatedAsGone(t *testing.T) {
	r, agent := newDeploymentGroupTestResource(t)
	agent.EXPECT().AddDeploymentGroup(gomock.Any(), gomock.Any()).Return(deploymentGroupAPI("g", "d"), nil)
	agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom")).Times(1)

	resp, _ := runDeploymentGroupCreate(t, r, deploymentGroupUnknownPlan("g", "d"))

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

// ── Update ────────────────────────────────────────────────────────────────────

func TestDeploymentGroupResource_Update_WaitsForTheRenameToBeVisible(t *testing.T) {
	r, agent := newDeploymentGroupTestResource(t)
	s := deploymentGroupResourceSchema(t).Schema

	var gotUpdate taskagent.UpdateDeploymentGroupArgs
	agent.EXPECT().UpdateDeploymentGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.UpdateDeploymentGroupArgs) (*taskagent.DeploymentGroup, error) {
			gotUpdate = a
			return deploymentGroupAPI("new", "d2"), nil
		},
	)
	// The first read still carries the old name: state must not be set from it.
	gomock.InOrder(
		agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).Return(deploymentGroupAPI("old", "d"), nil),
		agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).Return(deploymentGroupAPI("new", "d2", "web"), nil),
	)

	plan := deploymentGroupUnknownPlan("new", "d2")
	plan.ID = types.StringValue("91")
	prior := deploymentGroupStateModel("old", "d")
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: deploymentGroupRaw(t, prior)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: deploymentGroupRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: deploymentGroupRaw(t, prior)},
	}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "new", *gotUpdate.DeploymentGroup.Name)
	var state deploymentGroupModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "new", state.Name.ValueString())
	assert.Equal(t, "d2", state.Description.ValueString())
	assert.Equal(t, int64(14), state.PoolID.ValueInt64())
	assert.Equal(t, []attr.Value{types.StringValue("web")}, state.MachineTags.Elements())
}

func TestDeploymentGroupResource_Update_NeverReflectingTheWrite_Errors(t *testing.T) {
	r, agent := newDeploymentGroupTestResource(t)
	s := deploymentGroupResourceSchema(t).Schema
	agent.EXPECT().UpdateDeploymentGroup(gomock.Any(), gomock.Any()).Return(deploymentGroupAPI("new", "d"), nil)
	agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).Return(deploymentGroupAPI("old", "d"), nil).AnyTimes()

	plan := deploymentGroupUnknownPlan("new", "d")
	plan.ID = types.StringValue("91")
	prior := deploymentGroupStateModel("old", "d")
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: deploymentGroupRaw(t, prior)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: deploymentGroupRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: deploymentGroupRaw(t, prior)},
	}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), `name is "old", want "new"`)
}

// ── Read and import ───────────────────────────────────────────────────────────

func TestDeploymentGroupResource_Read(t *testing.T) {
	s := deploymentGroupResourceSchema(t).Schema
	read := func(t *testing.T, r *DeploymentGroupResource) *resource.ReadResponse {
		t.Helper()
		prior := deploymentGroupStateModel("g", "d")
		resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: deploymentGroupRaw(t, prior)}}
		r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: deploymentGroupRaw(t, prior)}}, resp)
		return resp
	}

	t.Run("fills the computed attributes", func(t *testing.T) {
		r, agent := newDeploymentGroupTestResource(t)
		agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).Return(deploymentGroupAPI("g", "d", "a", "b"), nil)
		resp := read(t, r)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var state deploymentGroupModel
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
		assert.Len(t, state.MachineTags.Elements(), 2)
		assert.Equal(t, "pool-g", state.PoolName.ValueString())
	})
	t.Run("404 removes the resource", func(t *testing.T) {
		r, agent := newDeploymentGroupTestResource(t)
		agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).Return(nil, deploymentGroupNotFound())
		resp := read(t, r)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("another error is returned, not treated as gone", func(t *testing.T) {
		r, agent := newDeploymentGroupTestResource(t)
		agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
		resp := read(t, r)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestDeploymentGroupResource_ImportState_MissingGroupIsAnError(t *testing.T) {
	r, agent := newDeploymentGroupTestResource(t)
	s := deploymentGroupResourceSchema(t).Schema
	agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).Return(nil, deploymentGroupNotFound())
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: deploymentGroupNullRaw(t)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: deploymentGroupTestProjectID.String() + "/91"}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Deployment group not found", resp.Diagnostics.Errors()[0].Summary())
}

func TestDeploymentGroupResource_ImportState_ExposesComputedAttributes(t *testing.T) {
	r, agent := newDeploymentGroupTestResource(t)
	s := deploymentGroupResourceSchema(t).Schema
	agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).Return(deploymentGroupAPI("g", "d", "web"), nil)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: deploymentGroupNullRaw(t)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: deploymentGroupTestProjectID.String() + "/91"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state deploymentGroupModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "Contoso Web", state.ProjectName.ValueString())
	assert.Equal(t, []attr.Value{types.StringValue("web")}, state.MachineTags.Elements())
}
