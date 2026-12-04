//go:build all || resource_build_definition_framework

package build

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func bdSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	resp := resource.SchemaResponse{}
	(&BuildDefinitionResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	return resp
}

func bdRaw(t *testing.T, m buildDefinitionModel) tftypes.Value {
	t.Helper()
	s := bdSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func bdNullRaw(t *testing.T) tftypes.Value {
	s := bdSchema(t).Schema
	return tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
}

func newBdResource(t *testing.T) (*BuildDefinitionResource, *azdosdkmocks.MockBuildClient) {
	t.Helper()
	m := azdosdkmocks.NewMockBuildClient(gomock.NewController(t))
	return &BuildDefinitionResource{client: &client.AggregatedClient{BuildClient: m, Ctx: context.Background()}}, m
}

// classicPlan is a plan for a classic designer pipeline with one job and one step whose
// service-defaulted attributes are unknown, as Terraform plans them.
func classicPlan(t *testing.T) buildDefinitionModel {
	t.Helper()
	m := newTestModel(t)
	m.SkipFirstRun = types.BoolValue(true)
	step := completeStep(buildDefinitionJobStepModel{
		DisplayName: types.StringValue("Run"), TaskID: types.StringValue(testCmdLineTaskID), TaskVersionSpec: types.StringValue("2.*"),
		TaskDefinitionType: types.StringUnknown(), RefName: types.StringUnknown(), Condition: types.StringUnknown(),
		Enabled: types.BoolUnknown(), AlwaysRun: types.BoolUnknown(), ContinueOnError: types.BoolUnknown(),
		TimeoutInMinutes: types.Int64Unknown(), RetryCountOnTaskFailure: types.Int64Unknown(),
		Environment: types.MapUnknown(types.StringType), Inputs: strMap(t, map[string]string{"script": "echo hi"}),
	})
	target := completeTarget(buildDefinitionJobTargetModel{
		Type: types.StringValue("AgentJob"), AgentSpecification: types.StringValue("ubuntu-latest"),
		AllowScriptsAuthAccessOption: types.BoolUnknown(), Demands: types.ListUnknown(types.StringType),
		ServerExecutionOptionsType: types.StringNull(),
	})
	m.Jobs = objList(t, bdFwJobObjType, completeJob(buildDefinitionJobModel{
		Name: types.StringValue("Build"), RefName: types.StringValue("Job_1"), Condition: types.StringUnknown(),
		JobTimeoutInMinutes: types.Int64Unknown(), JobCancelTimeoutInMinutes: types.Int64Unknown(), JobAuthorizationScope: types.StringUnknown(),
		Target: objList(t, bdFwJobTargetObjType, target), Steps: objList(t, bdFwJobStepObjType, step),
	}))
	m.AgentSpecification = types.StringValue("ubuntu-latest")
	return m
}

func classicDefinition(name string, revision int) *build.BuildDefinition {
	def := apiDefinition()
	def.Name = converter.String(name)
	def.Revision = converter.Int(revision)
	def.Process = decodeProcessRaw(classicOneJobJSON)
	return def
}

const classicOneJobJSON = `{"type":1,"target":{"agentSpecification":{"identifier":"ubuntu-latest"}},"phases":[{
  "name":"Build","refName":"Job_1","condition":"succeeded()","jobAuthorizationScope":"projectCollection",
  "jobTimeoutInMinutes":0,"jobCancelTimeoutInMinutes":1,
  "target":{"type":1,"allowScriptsAuthAccessOption":false,"executionOptions":{"type":0},"agentSpecification":{"identifier":"ubuntu-latest"}},
  "steps":[{"displayName":"Run","enabled":true,"alwaysRun":false,"continueOnError":false,"condition":"succeeded()",
    "timeoutInMinutes":0,"retryCountOnTaskFailure":0,"environment":{},"inputs":{"script":"echo hi"},
    "task":{"id":"` + testCmdLineTaskID + `","versionSpec":"2.*","definitionType":"task"}}]}]}`

func decodeProcessRaw(raw string) interface{} {
	var v interface{}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		panic(err)
	}
	return v
}

// Create builds state from the definition the write returned. No read is issued (the mock has no
// GetDefinition expectation, so one would fail the test): a read straight after a write can still
// return the previous revision.
func TestCreate_StateComesFromTheWriteResponse(t *testing.T) {
	r, m := newBdResource(t)
	s := bdSchema(t).Schema

	var sent *build.BuildDefinition
	m.EXPECT().CreateDefinition(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a build.CreateDefinitionArgs) (*build.BuildDefinition, error) {
			sent = a.Definition
			return classicDefinition("pipeline", 1), nil
		})

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: bdNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: bdRaw(t, classicPlan(t))}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	process, ok := sent.Process.(map[string]interface{})
	require.True(t, ok, "jobs send a designer process")
	assert.Equal(t, designerProcessType, process["type"])

	assert.True(t, resp.State.Raw.IsFullyKnown(), "no attribute may be left unknown after apply")
	var got buildDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "11", got.ID.ValueString())
	assert.Equal(t, int64(1), got.Revision.ValueInt64())
	assert.True(t, got.LatestBuild.IsNull(), "a new definition has no builds, and the attribute is never left unknown")
	require.Len(t, got.Jobs.Elements(), 1)
	var jobs []buildDefinitionJobModel
	require.False(t, got.Jobs.ElementsAs(context.Background(), &jobs, false).HasError())
	assert.Equal(t, "succeeded()", jobs[0].Condition.ValueString(), "service-defaulted attributes resolve from the response")
	assert.Equal(t, int64(1), jobs[0].JobCancelTimeoutInMinutes.ValueInt64())
}

func TestCreate_NoDefinitionInTheResponseIsAnError(t *testing.T) {
	r, m := newBdResource(t)
	s := bdSchema(t).Schema
	m.EXPECT().CreateDefinition(gomock.Any(), gomock.Any()).Return(&build.BuildDefinition{}, nil)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: bdNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: bdRaw(t, classicPlan(t))}}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

// Update builds state from the definition the write returned, so a rename is never reported
// back as the old name by a stale read.
func TestUpdate_StateComesFromTheWriteResponse(t *testing.T) {
	r, m := newBdResource(t)
	s := bdSchema(t).Schema

	prior := classicPlan(t)
	prior.ID = types.StringValue("11")
	prior.Revision = types.Int64Value(2)
	prior.LatestBuild = types.ObjectNull(bdFwLatestBuildObjType.AttrTypes)
	prior.LatestCompletedBuild = types.ObjectNull(bdFwLatestBuildObjType.AttrTypes)
	require.NoError(t, flattenBdFwDefinition(context.Background(), classicDefinition("old-name", 2), "proj-guid", &prior))

	plan := prior
	plan.Name = types.StringValue("new-name")
	plan.Revision = types.Int64Unknown()

	m.EXPECT().UpdateDefinition(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a build.UpdateDefinitionArgs) (*build.BuildDefinition, error) {
			assert.Equal(t, 2, *a.Definition.Revision, "the update is submitted against the revision held in state")
			assert.Equal(t, "new-name", *a.Definition.Name)
			return classicDefinition("new-name", 3), nil
		})

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: bdRaw(t, prior)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: bdRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: bdRaw(t, prior)},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	assert.True(t, resp.State.Raw.IsFullyKnown(), "no attribute may be left unknown after apply")
	var got buildDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "new-name", got.Name.ValueString())
	assert.Equal(t, int64(3), got.Revision.ValueInt64())
}

// Read asks for the latest build and publishes it; a definition that was never run has none.
func TestRead_ReportsTheLatestBuild(t *testing.T) {
	r, m := newBdResource(t)
	s := bdSchema(t).Schema

	state := classicPlan(t)
	state.ID = types.StringValue("11")
	state.LatestBuild = types.ObjectNull(bdFwLatestBuildObjType.AttrTypes)
	state.LatestCompletedBuild = types.ObjectNull(bdFwLatestBuildObjType.AttrTypes)

	status, result := build.BuildStatusValues.Completed, build.BuildResultValues.Succeeded
	def := classicDefinition("pipeline", 1)
	def.LatestBuild = &build.Build{Id: converter.Int(129), BuildNumber: converter.String("1.1"), Status: &status, Result: &result}
	m.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a build.GetDefinitionArgs) (*build.BuildDefinition, error) {
			require.NotNil(t, a.IncludeLatestBuilds)
			assert.True(t, *a.IncludeLatestBuilds, "latestBuild is only returned when asked for")
			return def, nil
		})

	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: bdRaw(t, state)}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: bdRaw(t, state)}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got buildDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(129), got.LatestBuild.Attributes()["id"].(types.Int64).ValueInt64())
	assert.Equal(t, "succeeded", got.LatestBuild.Attributes()["result"].(types.String).ValueString())
}
