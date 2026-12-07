//go:build all || deployment_target

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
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

const (
	deploymentTargetTestProject = "11111111-1111-1111-1111-111111111111"
	deploymentTargetTestGroup   = 12
	deploymentTargetTestID      = 345
)

// ── fixtures ──────────────────────────────────────────────────────────────────

func deploymentTargetResourceSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewDeploymentTargetResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func deploymentTargetTagSet(tags ...string) types.Set {
	elems := make([]attr.Value, 0, len(tags))
	for _, tag := range tags {
		elems = append(elems, types.StringValue(tag))
	}
	return types.SetValueMust(types.StringType, elems)
}

func deploymentTargetNullModel() deploymentTargetModel {
	return deploymentTargetModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), DeploymentGroupID: types.Int64Null(),
		TargetID: types.Int64Null(), Name: types.StringNull(), Tags: types.SetNull(types.StringType),
		Agent: types.ObjectNull(deploymentTargetAgentAttrTypes), Properties: types.MapNull(types.StringType),
	}
}

// deploymentTargetPlanModel is what a plan holds for a configured target: the
// identity set, the computed values unknown.
func deploymentTargetPlanModel(tags types.Set) deploymentTargetModel {
	m := deploymentTargetNullModel()
	m.ID = types.StringUnknown()
	m.ProjectID = types.StringValue(deploymentTargetTestProject)
	m.DeploymentGroupID = types.Int64Value(deploymentTargetTestGroup)
	m.TargetID = types.Int64Value(deploymentTargetTestID)
	m.Name = types.StringUnknown()
	m.Tags = tags
	m.Agent = types.ObjectUnknown(deploymentTargetAgentAttrTypes)
	m.Properties = types.MapUnknown(types.StringType)
	return m
}

func deploymentTargetRaw(t *testing.T, m deploymentTargetModel) tftypes.Value {
	t.Helper()
	s := deploymentTargetResourceSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func deploymentTargetNullRaw(t *testing.T) tftypes.Value {
	s := deploymentTargetResourceSchema(t).Schema
	return tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
}

func newDeploymentTargetResource(t *testing.T) (*DeploymentTargetResource, *azdosdkmocks.MockTaskagentClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
	return &DeploymentTargetResource{
		client:         &client.AggregatedClient{TaskAgentClient: agent, Ctx: context.Background()},
		settleInterval: time.Millisecond,
		settleTimeout:  50 * time.Millisecond,
	}, agent
}

func deploymentTargetAPI(tags ...string) *taskagent.DeploymentMachine {
	id := deploymentTargetTestID
	agentID := 9
	status := taskagent.TaskAgentStatusValues.Online
	return &taskagent.DeploymentMachine{
		Id:   &id,
		Tags: &tags,
		Agent: &taskagent.TaskAgent{
			Id: &agentID, Name: converter.String("web-01"), Status: &status,
			Version: converter.String("3.248.0"), Enabled: converter.Bool(true),
			OsDescription: converter.String("Linux 6.1"),
		},
		Properties: map[string]interface{}{
			"$type":   "System.Collections.Hashtable",
			"$count":  float64(2),
			"Region":  map[string]interface{}{"$type": "System.String", "$value": "west"},
			"Version": map[string]interface{}{"$type": "System.Int32", "$value": float64(4)},
		},
	}
}

func deploymentTargetNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
}

func deploymentTargetServerError() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("boom")}
}

func runDeploymentTargetCreate(t *testing.T, r *DeploymentTargetResource, plan deploymentTargetModel) (*resource.CreateResponse, deploymentTargetModel) {
	t.Helper()
	s := deploymentTargetResourceSchema(t).Schema
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: deploymentTargetNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{
		Plan: tfsdk.Plan{Schema: s, Raw: deploymentTargetRaw(t, plan)},
	}, resp)
	var state deploymentTargetModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
	}
	return resp, state
}

func deploymentTargetStateModel(tags ...string) deploymentTargetModel {
	m := deploymentTargetPlanModel(deploymentTargetTagSet(tags...))
	flat, _ := deploymentTargetFlattenMachine(deploymentTargetAPI(tags...))
	m.ID = types.StringValue("345")
	m.Name = flat.Name
	m.Agent = flat.Agent
	m.Properties = flat.Properties
	return m
}

// ── flattening ────────────────────────────────────────────────────────────────

func TestFlattenDeploymentTarget(t *testing.T) {
	t.Run("every field is carried over", func(t *testing.T) {
		v, diags := deploymentTargetFlattenMachine(deploymentTargetAPI("web", "prod"))
		require.False(t, diags.HasError(), "%v", diags)
		assert.Equal(t, int64(deploymentTargetTestID), v.TargetID.ValueInt64())
		assert.Equal(t, "web-01", v.Name.ValueString())
		assert.True(t, v.Tags.Equal(deploymentTargetTagSet("prod", "web")))
		attrs := v.Agent.Attributes()
		assert.Equal(t, types.Int64Value(9), attrs["id"])
		assert.Equal(t, types.StringValue("online"), attrs["status"])
		assert.Equal(t, types.StringValue("3.248.0"), attrs["version"])
		assert.Equal(t, types.BoolValue(true), attrs["enabled"])
		assert.Equal(t, types.StringValue("Linux 6.1"), attrs["os_description"])
	})
	t.Run("the property bag is unwrapped and its markers dropped", func(t *testing.T) {
		v, _ := deploymentTargetFlattenMachine(deploymentTargetAPI())
		assert.Equal(t, map[string]attr.Value{
			"Region":  types.StringValue("west"),
			"Version": types.StringValue("4"),
		}, v.Properties.Elements())
	})
	t.Run("a non-scalar property is kept as JSON text", func(t *testing.T) {
		got := flattenDeploymentTargetProperties(map[string]interface{}{
			"Nested": map[string]interface{}{"a": "b"},
			"Flag":   true,
			"Empty":  nil,
		})
		assert.Equal(t, types.StringValue(`{"a":"b"}`), got["Nested"])
		assert.Equal(t, types.StringValue("true"), got["Flag"])
		assert.Equal(t, types.StringValue(""), got["Empty"])
	})
	t.Run("a target without agent, tags or properties", func(t *testing.T) {
		id := 1
		v, diags := deploymentTargetFlattenMachine(&taskagent.DeploymentMachine{Id: &id})
		require.False(t, diags.HasError())
		assert.True(t, v.Agent.IsNull())
		assert.True(t, v.Name.IsNull())
		assert.Empty(t, v.Tags.Elements())
		assert.Empty(t, v.Properties.Elements())
	})
	t.Run("no target is an error", func(t *testing.T) {
		_, diags := deploymentTargetFlattenMachine(nil)
		assert.True(t, diags.HasError())
	})
}

func TestDeploymentTargetSameTags(t *testing.T) {
	assert.True(t, deploymentTargetSameTags(nil, []string{}))
	assert.True(t, deploymentTargetSameTags([]string{"b", "a"}, []string{"a", "b"}))
	assert.False(t, deploymentTargetSameTags([]string{"a"}, []string{"a", "b"}))
	assert.False(t, deploymentTargetSameTags([]string{"a"}, []string{"A"}))
}

// ── resource schema ───────────────────────────────────────────────────────────

func TestDeploymentTargetResource_Schema(t *testing.T) {
	attrs := deploymentTargetResourceSchema(t).Schema.Attributes
	for _, name := range []string{"project_id", "deployment_group_id", "target_id"} {
		require.Contains(t, attrs, name)
		assert.True(t, attrs[name].IsRequired(), "%q must be Required", name)
	}
	tags := attrs["tags"]
	assert.True(t, tags.IsOptional() && tags.IsComputed(), "tags must be Optional and Computed")
	for _, name := range []string{"id", "name", "agent", "properties"} {
		require.Contains(t, attrs, name)
		assert.True(t, attrs[name].IsComputed() && !attrs[name].IsOptional(), "%q must be Computed only", name)
	}
}

// ── Create ────────────────────────────────────────────────────────────────────

func TestDeploymentTargetResource_Create_SetsTagsFromTheWriteAnswer(t *testing.T) {
	r, agent := newDeploymentTargetResource(t)
	// One read before the write: a stale read after it must never be needed.
	agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetAPI("old"), nil).Times(1)
	agent.EXPECT().UpdateDeploymentTargets(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.UpdateDeploymentTargetsArgs) (*[]taskagent.DeploymentMachine, error) {
			assert.Equal(t, deploymentTargetTestProject, *args.Project)
			assert.Equal(t, deploymentTargetTestGroup, *args.DeploymentGroupId)
			require.Len(t, *args.Machines, 1)
			assert.Equal(t, deploymentTargetTestID, *(*args.Machines)[0].Id)
			assert.ElementsMatch(t, []string{"db", "web"}, *(*args.Machines)[0].Tags)
			return &[]taskagent.DeploymentMachine{*deploymentTargetAPI("web", "db")}, nil
		},
	).Times(1)

	resp, state := runDeploymentTargetCreate(t, r, deploymentTargetPlanModel(deploymentTargetTagSet("web", "db")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "345", state.ID.ValueString())
	assert.True(t, state.Tags.Equal(deploymentTargetTagSet("db", "web")))
	assert.Equal(t, "web-01", state.Name.ValueString())
	assert.Equal(t, types.StringValue("online"), state.Agent.Attributes()["status"])
	assert.Equal(t, types.StringValue("west"), state.Properties.Elements()["Region"])
}

func TestDeploymentTargetResource_Create_WaitsForAStaleRead(t *testing.T) {
	r, agent := newDeploymentTargetResource(t)
	gomock.InOrder(
		agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetAPI("old"), nil),
		// The write answers without the target; the next reads still serve the old tags.
		agent.EXPECT().UpdateDeploymentTargets(gomock.Any(), gomock.Any()).Return(&[]taskagent.DeploymentMachine{}, nil),
		agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetAPI("old"), nil).Times(2),
		agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetAPI("fresh"), nil),
	)

	resp, state := runDeploymentTargetCreate(t, r, deploymentTargetPlanModel(deploymentTargetTagSet("fresh")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, state.Tags.Equal(deploymentTargetTagSet("fresh")))
}

func TestDeploymentTargetResource_Create_TimesOutWhenTheReadNeverCatchesUp(t *testing.T) {
	r, agent := newDeploymentTargetResource(t)
	agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetAPI("old"), nil).AnyTimes()
	agent.EXPECT().UpdateDeploymentTargets(gomock.Any(), gomock.Any()).Return(&[]taskagent.DeploymentMachine{}, nil)

	resp, _ := runDeploymentTargetCreate(t, r, deploymentTargetPlanModel(deploymentTargetTagSet("fresh")))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "fresh")
}

func TestDeploymentTargetResource_Create_WithoutTagsKeepsTheServersAndWritesNothing(t *testing.T) {
	r, agent := newDeploymentTargetResource(t)
	agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetAPI("kept"), nil).Times(1)

	resp, state := runDeploymentTargetCreate(t, r, deploymentTargetPlanModel(types.SetUnknown(types.StringType)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, state.Tags.Equal(deploymentTargetTagSet("kept")))
}

func TestDeploymentTargetResource_Create_MatchingTagsWriteNothing(t *testing.T) {
	r, agent := newDeploymentTargetResource(t)
	agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetAPI("a", "b"), nil).Times(1)

	resp, _ := runDeploymentTargetCreate(t, r, deploymentTargetPlanModel(deploymentTargetTagSet("b", "a")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestDeploymentTargetResource_Create_ClearingTagsSendsAnEmptyList(t *testing.T) {
	r, agent := newDeploymentTargetResource(t)
	agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetAPI("a"), nil)
	agent.EXPECT().UpdateDeploymentTargets(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.UpdateDeploymentTargetsArgs) (*[]taskagent.DeploymentMachine, error) {
			require.NotNil(t, (*args.Machines)[0].Tags)
			assert.Empty(t, *(*args.Machines)[0].Tags)
			return &[]taskagent.DeploymentMachine{*deploymentTargetAPI()}, nil
		},
	)

	resp, state := runDeploymentTargetCreate(t, r, deploymentTargetPlanModel(deploymentTargetTagSet()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, state.Tags.Elements())
}

func TestDeploymentTargetResource_Create_UnregisteredTargetNamesTheAgentStep(t *testing.T) {
	r, agent := newDeploymentTargetResource(t)
	agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(nil, deploymentTargetNotFound())

	resp, _ := runDeploymentTargetCreate(t, r, deploymentTargetPlanModel(deploymentTargetTagSet("a")))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "register the agent")
}

func TestDeploymentTargetResource_Create_ReadFailureIsReturned(t *testing.T) {
	r, agent := newDeploymentTargetResource(t)
	agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(nil, deploymentTargetServerError())

	resp, _ := runDeploymentTargetCreate(t, r, deploymentTargetPlanModel(deploymentTargetTagSet("a")))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error reading deployment target", resp.Diagnostics.Errors()[0].Summary())
}

func TestDeploymentTargetResource_Create_WriteFailureIsReturned(t *testing.T) {
	r, agent := newDeploymentTargetResource(t)
	agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetAPI("old"), nil)
	agent.EXPECT().UpdateDeploymentTargets(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))

	resp, _ := runDeploymentTargetCreate(t, r, deploymentTargetPlanModel(deploymentTargetTagSet("a")))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

// ── Read ──────────────────────────────────────────────────────────────────────

func runDeploymentTargetRead(t *testing.T, r *DeploymentTargetResource, state deploymentTargetModel) (*resource.ReadResponse, tfsdk.State) {
	t.Helper()
	s := deploymentTargetResourceSchema(t).Schema
	in := tfsdk.State{Schema: s, Raw: deploymentTargetRaw(t, state)}
	resp := &resource.ReadResponse{State: in}
	r.Read(context.Background(), resource.ReadRequest{State: in}, resp)
	return resp, resp.State
}

func TestDeploymentTargetResource_Read(t *testing.T) {
	t.Run("a deleted target leaves the state", func(t *testing.T) {
		r, agent := newDeploymentTargetResource(t)
		agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(nil, deploymentTargetNotFound())
		resp, state := runDeploymentTargetRead(t, r, deploymentTargetStateModel("a"))
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, state.Raw.IsNull(), "the resource must be removed from state")
	})
	t.Run("another error is a diagnostic, not a removal", func(t *testing.T) {
		r, agent := newDeploymentTargetResource(t)
		agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(nil, deploymentTargetServerError())
		resp, state := runDeploymentTargetRead(t, r, deploymentTargetStateModel("a"))
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, state.Raw.IsNull())
	})
	t.Run("tags changed outside Terraform are read back", func(t *testing.T) {
		r, agent := newDeploymentTargetResource(t)
		agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetAPI("x", "y"), nil)
		resp, state := runDeploymentTargetRead(t, r, deploymentTargetStateModel("a"))
		require.False(t, resp.Diagnostics.HasError())
		var got deploymentTargetModel
		require.False(t, state.Get(context.Background(), &got).HasError())
		assert.True(t, got.Tags.Equal(deploymentTargetTagSet("x", "y")))
	})
}

// ── Update ────────────────────────────────────────────────────────────────────

func runDeploymentTargetUpdate(t *testing.T, r *DeploymentTargetResource, prior, plan deploymentTargetModel) (*resource.UpdateResponse, deploymentTargetModel) {
	t.Helper()
	s := deploymentTargetResourceSchema(t).Schema
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: deploymentTargetRaw(t, prior)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: deploymentTargetRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: deploymentTargetRaw(t, prior)},
	}, resp)
	var got deploymentTargetModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestDeploymentTargetResource_Update_ChangedTagsAreWritten(t *testing.T) {
	r, agent := newDeploymentTargetResource(t)
	agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetAPI("a"), nil).Times(1)
	agent.EXPECT().UpdateDeploymentTargets(gomock.Any(), gomock.Any()).Return(
		&[]taskagent.DeploymentMachine{*deploymentTargetAPI("a", "b")}, nil,
	)

	plan := deploymentTargetStateModel("a", "b")
	plan.Name, plan.Agent, plan.Properties = types.StringUnknown(), types.ObjectUnknown(deploymentTargetAgentAttrTypes), types.MapUnknown(types.StringType)
	resp, got := runDeploymentTargetUpdate(t, r, deploymentTargetStateModel("a"), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.Tags.Equal(deploymentTargetTagSet("a", "b")))
	assert.Equal(t, "web-01", got.Name.ValueString())
}

func TestDeploymentTargetResource_Update_WaitsForAStaleRead(t *testing.T) {
	r, agent := newDeploymentTargetResource(t)
	gomock.InOrder(
		agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetAPI("a"), nil),
		agent.EXPECT().UpdateDeploymentTargets(gomock.Any(), gomock.Any()).Return(&[]taskagent.DeploymentMachine{}, nil),
		agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetAPI("a"), nil),
		agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetAPI("b"), nil),
	)
	resp, got := runDeploymentTargetUpdate(t, r, deploymentTargetStateModel("a"), deploymentTargetStateModel("b"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.Tags.Equal(deploymentTargetTagSet("b")))
}

func TestDeploymentTargetResource_Update_UnchangedTagsWriteNothing(t *testing.T) {
	r, agent := newDeploymentTargetResource(t)
	agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetAPI("a"), nil).Times(1)
	resp, _ := runDeploymentTargetUpdate(t, r, deploymentTargetStateModel("a"), deploymentTargetStateModel("a"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

// ── Delete ────────────────────────────────────────────────────────────────────

func runDeploymentTargetDelete(t *testing.T, r *DeploymentTargetResource) *resource.DeleteResponse {
	t.Helper()
	s := deploymentTargetResourceSchema(t).Schema
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{
		State: tfsdk.State{Schema: s, Raw: deploymentTargetRaw(t, deploymentTargetStateModel("a"))},
	}, resp)
	return resp
}

func TestDeploymentTargetResource_Delete(t *testing.T) {
	t.Run("removes the registration", func(t *testing.T) {
		r, agent := newDeploymentTargetResource(t)
		agent.EXPECT().DeleteDeploymentTarget(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args taskagent.DeleteDeploymentTargetArgs) error {
				assert.Equal(t, deploymentTargetTestProject, *args.Project)
				assert.Equal(t, deploymentTargetTestGroup, *args.DeploymentGroupId)
				assert.Equal(t, deploymentTargetTestID, *args.TargetId)
				return nil
			},
		)
		assert.False(t, runDeploymentTargetDelete(t, r).Diagnostics.HasError())
	})
	t.Run("a target that is already gone is not an error", func(t *testing.T) {
		r, agent := newDeploymentTargetResource(t)
		agent.EXPECT().DeleteDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetNotFound())
		assert.False(t, runDeploymentTargetDelete(t, r).Diagnostics.HasError())
	})
	t.Run("another error is returned", func(t *testing.T) {
		r, agent := newDeploymentTargetResource(t)
		agent.EXPECT().DeleteDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetServerError())
		assert.True(t, runDeploymentTargetDelete(t, r).Diagnostics.HasError())
	})
}

// ── Import ────────────────────────────────────────────────────────────────────

func TestDeploymentTargetResource_ImportState(t *testing.T) {
	s := deploymentTargetResourceSchema(t).Schema
	run := func(id string) (*resource.ImportStateResponse, deploymentTargetModel) {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: deploymentTargetNullRaw(t)}}
		NewDeploymentTargetResource().(*DeploymentTargetResource).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		var got deploymentTargetModel
		if !resp.Diagnostics.HasError() {
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
		}
		return resp, got
	}

	resp, got := run(deploymentTargetTestProject + "/12/345")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, deploymentTargetTestProject, got.ProjectID.ValueString())
	assert.Equal(t, int64(12), got.DeploymentGroupID.ValueInt64())
	assert.Equal(t, int64(345), got.TargetID.ValueInt64())

	for _, bad := range []string{"", "345", "p/12", "p/x/345", "p/12/y", "/12/345", "p/12/345/6"} {
		resp, _ := run(bad)
		assert.True(t, resp.Diagnostics.HasError(), "%q must be rejected", bad)
	}
}

// ── data source ───────────────────────────────────────────────────────────────

func deploymentTargetDataSchema(t *testing.T) datasource.SchemaResponse {
	t.Helper()
	var resp datasource.SchemaResponse
	NewDeploymentTargetDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func deploymentTargetDataConfig(t *testing.T, targetID types.Int64, name types.String) tfsdk.Config {
	t.Helper()
	s := deploymentTargetDataSchema(t).Schema
	m := deploymentTargetDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue(deploymentTargetTestProject),
		DeploymentGroupID: types.Int64Value(deploymentTargetTestGroup),
		TargetID:          targetID, Name: name, Tags: types.SetNull(types.StringType),
		Agent: types.ObjectNull(deploymentTargetAgentAttrTypes), Properties: types.MapNull(types.StringType),
	}
	cfg := tfsdk.Config{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	state := tfsdk.State{Schema: s, Raw: cfg.Raw}
	require.False(t, state.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: state.Raw}
}

func runDeploymentTargetDataRead(t *testing.T, agent *azdosdkmocks.MockTaskagentClient, cfg tfsdk.Config) (*datasource.ReadResponse, deploymentTargetDataModel) {
	t.Helper()
	d := &DeploymentTargetDataSource{client: &client.AggregatedClient{TaskAgentClient: agent, Ctx: context.Background()}}
	s := deploymentTargetDataSchema(t).Schema
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	var got deploymentTargetDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestDeploymentTargetDataSource_Read_ByID(t *testing.T) {
	ctrl := gomock.NewController(t)
	agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
	agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(deploymentTargetAPI("web"), nil)

	resp, got := runDeploymentTargetDataRead(t, agent, deploymentTargetDataConfig(t, types.Int64Value(deploymentTargetTestID), types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "345", got.ID.ValueString())
	assert.Equal(t, "web-01", got.Name.ValueString())
	assert.True(t, got.Tags.Equal(deploymentTargetTagSet("web")))
	assert.Equal(t, types.StringValue("Linux 6.1"), got.Agent.Attributes()["os_description"])
	assert.Equal(t, types.StringValue("west"), got.Properties.Elements()["Region"])
}

func TestDeploymentTargetDataSource_Read_ByName(t *testing.T) {
	other := deploymentTargetAPI("x")
	other.Agent.Name = converter.String("web-02")
	otherID := 999
	other.Id = &otherID

	t.Run("one match", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
		agent.EXPECT().GetDeploymentTargets(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args taskagent.GetDeploymentTargetsArgs) (*taskagent.GetDeploymentTargetsResponseValue, error) {
				assert.Equal(t, "web-01", *args.Name)
				return &taskagent.GetDeploymentTargetsResponseValue{Value: []taskagent.DeploymentMachine{*other, *deploymentTargetAPI("web")}}, nil
			},
		)
		resp, got := runDeploymentTargetDataRead(t, agent, deploymentTargetDataConfig(t, types.Int64Null(), types.StringValue("web-01")))
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, int64(deploymentTargetTestID), got.TargetID.ValueInt64())
	})
	t.Run("no match is an error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
		agent.EXPECT().GetDeploymentTargets(gomock.Any(), gomock.Any()).Return(&taskagent.GetDeploymentTargetsResponseValue{Value: []taskagent.DeploymentMachine{*other}}, nil)
		resp, _ := runDeploymentTargetDataRead(t, agent, deploymentTargetDataConfig(t, types.Int64Null(), types.StringValue("web-01")))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no deployment target is named")
	})
	t.Run("several matches are an error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
		agent.EXPECT().GetDeploymentTargets(gomock.Any(), gomock.Any()).Return(&taskagent.GetDeploymentTargetsResponseValue{
			Value: []taskagent.DeploymentMachine{*deploymentTargetAPI(), *deploymentTargetAPI()},
		}, nil)
		resp, _ := runDeploymentTargetDataRead(t, agent, deploymentTargetDataConfig(t, types.Int64Null(), types.StringValue("web-01")))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "target_id")
	})
	t.Run("a list error is returned", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
		agent.EXPECT().GetDeploymentTargets(gomock.Any(), gomock.Any()).Return(nil, deploymentTargetServerError())
		resp, _ := runDeploymentTargetDataRead(t, agent, deploymentTargetDataConfig(t, types.Int64Null(), types.StringValue("web-01")))
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestDeploymentTargetDataSource_Read_LookupErrorByIDIsReturned(t *testing.T) {
	ctrl := gomock.NewController(t)
	agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
	agent.EXPECT().GetDeploymentTarget(gomock.Any(), gomock.Any()).Return(nil, deploymentTargetNotFound())
	resp, _ := runDeploymentTargetDataRead(t, agent, deploymentTargetDataConfig(t, types.Int64Value(deploymentTargetTestID), types.StringNull()))
	assert.True(t, resp.Diagnostics.HasError())
}

func TestDeploymentTargetDataSource_ConfigValidators(t *testing.T) {
	validate := func(targetID types.Int64, name types.String) int {
		req := datasource.ValidateConfigRequest{Config: deploymentTargetDataConfig(t, targetID, name)}
		n := 0
		for _, v := range NewDeploymentTargetDataSource().(*DeploymentTargetDataSource).ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), req, resp)
			n += len(resp.Diagnostics.Errors())
		}
		return n
	}
	assert.Zero(t, validate(types.Int64Value(1), types.StringNull()))
	assert.Zero(t, validate(types.Int64Null(), types.StringValue("web-01")))
	assert.NotZero(t, validate(types.Int64Null(), types.StringNull()), "neither key set")
	assert.NotZero(t, validate(types.Int64Value(1), types.StringValue("web-01")), "both keys set")
}
