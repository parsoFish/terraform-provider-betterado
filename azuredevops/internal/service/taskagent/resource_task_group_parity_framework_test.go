//go:build all || resource_task_group_framework

package taskagent

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/distributedtaskcommon"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type taskGroupParityHarness struct {
	r      *TaskGroupResource
	mock   *azdosdkmocks.MockTaskagentClient
	core   *azdosdkmocks.MockCoreClient
	schema resource.SchemaResponse
}

func newTaskGroupParityHarness(t *testing.T) taskGroupParityHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	coreMock := azdosdkmocks.NewMockCoreClient(ctrl)
	sch := resource.SchemaResponse{}
	NewTaskGroupResource().Schema(context.Background(), resource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)
	return taskGroupParityHarness{
		r: &TaskGroupResource{client: &client.AggregatedClient{
			TaskAgentClient: mock, CoreClient: coreMock, Ctx: context.Background(),
		}},
		mock: mock, core: coreMock, schema: sch,
	}
}

// taskGroupParityModel is a model as the framework hands it over for a plan:
// computed attributes that are not configured are unknown.
func taskGroupParityModel(t *testing.T, name string) taskGroupModel {
	t.Helper()
	ctx := context.Background()
	taskID := uuid.New().String()
	tasks, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: taskAttrTypes()}, []taskStepModel{{
		DisplayName: types.StringValue("Step"), TaskID: types.StringValue(taskID), TaskVersion: types.StringValue("2.*"),
		TaskDefinitionType: types.StringValue("task"), Enabled: types.BoolValue(true), AlwaysRun: types.BoolValue(false),
		ContinueOnError: types.BoolValue(false), Condition: types.StringValue("succeeded()"),
		TimeoutInMinutes: types.Int64Value(0), RetryCountOnTaskFailure: types.Int64Value(0),
		Inputs: types.MapNull(types.StringType), Environment: types.MapNull(types.StringType),
	}})
	require.False(t, d.HasError(), "%v", d)
	unknownStr := types.StringUnknown()
	unknownBool := types.BoolUnknown()
	m := taskGroupModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue(uuid.New().String()),
		Name: types.StringValue(name), FriendlyName: types.StringValue(name), Category: types.StringValue("Build"),
		Description: types.StringValue(""), Author: types.StringValue(""), IconURL: types.StringValue(""),
		InstanceNameFormat: types.StringValue(""),
		RunsOn:             types.ListUnknown(types.StringType),
		Revision:           types.Int64Unknown(), DefinitionType: unknownStr,
		Version: types.ListUnknown(types.ObjectType{AttrTypes: versionAttrTypes()}),
		Input:   types.ListUnknown(types.ObjectType{AttrTypes: inputAttrTypes()}),
		Task:    tasks,
		Comment: unknownStr, DeleteComment: types.StringNull(),
		CreatedBy: unknownStr, CreatedOn: unknownStr, ModifiedBy: unknownStr, ModifiedOn: unknownStr,
		Deleted: unknownBool, Deprecated: unknownBool, Disabled: unknownBool, ContentsUploaded: unknownBool,
		ContributionIdentifier: unknownStr, ContributionVersion: unknownStr, HelpMarkdown: unknownStr,
		HelpURL: unknownStr, HostType: unknownStr, MinimumAgentVersion: unknownStr,
		AgentExecution: unknownStr, Execution: unknownStr, Demands: unknownStr, Groups: unknownStr,
		DataSourceBindings: unknownStr,
	}
	taskGroupUnknownExtras(&m)
	return m
}

func taskGroupParityAPI(id uuid.UUID, name string, revision int) *taskagent.TaskGroup {
	created := azuredevops.Time{Time: time.Date(2026, 7, 2, 12, 41, 8, 0, time.UTC)}
	modified := azuredevops.Time{Time: time.Date(2026, 7, 3, 9, 0, 1, 0, time.UTC)}
	ident := &webapi.IdentityRef{DisplayName: converter.String("Owner Person")}
	taskID := uuid.MustParse("d9bafed4-0b18-4f58-968d-86655b4d2ce9")
	return &taskagent.TaskGroup{
		Id: &id, Name: &name, FriendlyName: &name, Category: converter.String("Build"),
		Description: converter.String(""), Author: converter.String(""), IconUrl: converter.String(""),
		InstanceNameFormat: converter.String(""), Revision: &revision, DefinitionType: converter.String("metaTask"),
		RunsOn:  &[]string{"Agent"},
		Version: &taskagent.TaskVersion{Major: converter.Int(1), Minor: converter.Int(0), Patch: converter.Int(0), IsTest: converter.Bool(false)},
		Tasks: &[]taskagent.TaskGroupStep{{
			DisplayName: converter.String("Step"), Enabled: converter.Bool(true), Condition: converter.String("succeeded()"),
			Task: &taskagent.TaskDefinitionReference{Id: &taskID, VersionSpec: converter.String("2.*"), DefinitionType: converter.String("task")},
		}},
		CreatedBy: ident, CreatedOn: &created, ModifiedBy: ident, ModifiedOn: &modified,
	}
}

func (h taskGroupParityHarness) plan(t *testing.T, m taskGroupModel) tfsdk.Plan {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return tfsdk.Plan{Schema: h.schema.Schema, Raw: st.Raw}
}

func (h taskGroupParityHarness) state(t *testing.T, m taskGroupModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	diags := st.Set(context.Background(), m)
	require.False(t, diags.HasError(), "%v", diags)
	return st
}

func (h taskGroupParityHarness) create(t *testing.T, m taskGroupModel) (*resource.CreateResponse, taskGroupModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, m)}, resp)
	var out taskGroupModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

// taskGroupParityPrior is the state the group has after a create: every
// attribute known.
func taskGroupParityPrior(t *testing.T, h taskGroupParityHarness, id uuid.UUID, name string) taskGroupModel {
	t.Helper()
	m := taskGroupParityModel(t, name)
	diags := flattenTaskGroupResource(context.Background(), &m, taskGroupParityAPI(id, name, 1))
	require.False(t, diags.HasError(), "%v", diags)
	return m
}

func TestUnitTaskGroup_Create_StateComesFromTheWriteResponse(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	id := uuid.New()
	// No GetTaskGroups expectation: a read right after the write is stale and must not be issued.
	var sent *taskagent.TaskGroupCreateParameter
	h.mock.EXPECT().AddTaskGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.AddTaskGroupArgs) (*taskagent.TaskGroup, error) {
			sent = a.TaskGroup
			return taskGroupParityAPI(id, "tg1", 1), nil
		},
	)

	resp, got := h.create(t, taskGroupParityModel(t, "tg1"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "tg1", *sent.Name)
	assert.Equal(t, id.String(), got.ID.ValueString())
	assert.Equal(t, int64(1), got.Revision.ValueInt64())
	assert.Equal(t, "Owner Person", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-07-02T12:41:08Z", got.CreatedOn.ValueString())
	assert.Equal(t, "Owner Person", got.ModifiedBy.ValueString())
	assert.Equal(t, "2026-07-03T09:00:01Z", got.ModifiedOn.ValueString())
	assert.Equal(t, "", got.Comment.ValueString())
	assert.False(t, got.Deleted.IsUnknown() || got.Deleted.ValueBool())
	assert.Equal(t, "", got.Demands.ValueString(), "an attribute the service omits is empty, never unknown")
	assert.False(t, got.AgentExecution.IsUnknown())
}

func TestUnitTaskGroup_Create_RecordsTheCommentWithAFollowUpUpdate(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	id := uuid.New()
	h.mock.EXPECT().AddTaskGroup(gomock.Any(), gomock.Any()).Return(taskGroupParityAPI(id, "tg2", 1), nil)

	var sent *taskagent.TaskGroupUpdateParameter
	h.mock.EXPECT().UpdateTaskGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.UpdateTaskGroupArgs) (*taskagent.TaskGroup, error) {
			sent = a.TaskGroup
			tg := taskGroupParityAPI(id, "tg2", 2)
			tg.Comment = converter.String("first revision")
			return tg, nil
		},
	)

	m := taskGroupParityModel(t, "tg2")
	m.Comment = types.StringValue("first revision")
	resp, got := h.create(t, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "first revision", *sent.Comment)
	require.NotNil(t, sent.Version, "the plan left version unknown: the follow-up carries the created group's")
	assert.Equal(t, 1, *sent.Version.Major)
	require.NotNil(t, sent.RunsOn)
	assert.Equal(t, []string{"Agent"}, *sent.RunsOn)
	require.NotNil(t, sent.Tasks)
	assert.Equal(t, 1, *sent.Revision, "the follow-up update targets the revision just created")
	assert.Equal(t, id, *sent.Id)
	assert.Equal(t, "first revision", got.Comment.ValueString())
	assert.Equal(t, int64(2), got.Revision.ValueInt64())
}

// The service answers "not found" to an update of a group it created a moment ago.
func TestUnitTaskGroup_Create_CommentUpdateWaitsUntilTheGroupIsVisible(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	h.r.visibleTimeout, h.r.visibleInterval = time.Second, time.Millisecond
	id := uuid.New()
	h.mock.EXPECT().AddTaskGroup(gomock.Any(), gomock.Any()).Return(taskGroupParityAPI(id, "tg2b", 1), nil)

	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound), Message: converter.String("Task group not found.")}
	calls := 0
	h.mock.EXPECT().UpdateTaskGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ taskagent.UpdateTaskGroupArgs) (*taskagent.TaskGroup, error) {
			calls++
			if calls < 3 {
				return nil, notFound
			}
			tg := taskGroupParityAPI(id, "tg2b", 2)
			tg.Comment = converter.String("note")
			return tg, nil
		},
	).Times(3)

	m := taskGroupParityModel(t, "tg2b")
	m.Comment = types.StringValue("note")
	resp, got := h.create(t, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "note", got.Comment.ValueString())
}

func TestUnitTaskGroup_Create_CommentUpdateGivesUpWhenTheGroupStaysInvisible(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	h.r.visibleTimeout, h.r.visibleInterval = 20*time.Millisecond, time.Millisecond
	id := uuid.New()
	h.mock.EXPECT().AddTaskGroup(gomock.Any(), gomock.Any()).Return(taskGroupParityAPI(id, "tg2c", 1), nil)
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound), Message: converter.String("Task group not found.")}
	h.mock.EXPECT().UpdateTaskGroup(gomock.Any(), gomock.Any()).Return(nil, notFound).MinTimes(2)

	m := taskGroupParityModel(t, "tg2c")
	m.Comment = types.StringValue("note")
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, m)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "still not visible")
}

func TestUnitTaskGroup_Create_FailedCommentUpdateLeavesTaintedState(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	id := uuid.New()
	h.mock.EXPECT().AddTaskGroup(gomock.Any(), gomock.Any()).Return(taskGroupParityAPI(id, "tg3", 1), nil)
	h.mock.EXPECT().UpdateTaskGroup(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	m := taskGroupParityModel(t, "tg3")
	m.Comment = types.StringValue("note")
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, m)}, resp)

	require.True(t, resp.Diagnostics.HasError())
	var got taskGroupModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, id.String(), got.ID.ValueString(), "the created group is kept in state so it is not orphaned")
}

func TestUnitTaskGroup_Create_NoCommentMeansNoFollowUp(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	h.mock.EXPECT().AddTaskGroup(gomock.Any(), gomock.Any()).Return(taskGroupParityAPI(uuid.New(), "tg4", 1), nil)
	// no UpdateTaskGroup expectation
	m := taskGroupParityModel(t, "tg4")
	m.Comment = types.StringNull()
	resp, _ := h.create(t, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestUnitTaskGroup_Update_SendsCommentAndBuildsStateFromTheResponse(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	id := uuid.New()
	prior := taskGroupParityPrior(t, h, id, "tg5")

	plan := prior
	plan.Description = types.StringValue("changed")
	plan.Comment = types.StringValue("why it changed")
	plan.ModifiedOn = types.StringUnknown()
	plan.Revision = types.Int64Unknown()

	var sent *taskagent.TaskGroupUpdateParameter
	h.mock.EXPECT().UpdateTaskGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.UpdateTaskGroupArgs) (*taskagent.TaskGroup, error) {
			sent = a.TaskGroup
			tg := taskGroupParityAPI(id, "tg5", 2)
			tg.Description = converter.String("changed")
			tg.Comment = converter.String("why it changed")
			return tg, nil
		},
	)

	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "why it changed", *sent.Comment)
	assert.Equal(t, 1, *sent.Revision)
	var got taskGroupModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "why it changed", got.Comment.ValueString())
	assert.Equal(t, "changed", got.Description.ValueString())
	assert.Equal(t, int64(2), got.Revision.ValueInt64())
}

// A plan that leaves version, input and runs_on unknown must not drop them from the group.
func TestUnitTaskGroup_Update_UnknownListsKeepTheStoredValues(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	id := uuid.New()
	prior := taskGroupParityPrior(t, h, id, "tg5b")
	plan := prior
	plan.Description = types.StringValue("changed")
	plan.Version = types.ListUnknown(types.ObjectType{AttrTypes: versionAttrTypes()})
	plan.Input = types.ListUnknown(types.ObjectType{AttrTypes: inputAttrTypes()})
	plan.RunsOn = types.ListUnknown(types.StringType)

	var sent *taskagent.TaskGroupUpdateParameter
	h.mock.EXPECT().UpdateTaskGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.UpdateTaskGroupArgs) (*taskagent.TaskGroup, error) {
			sent = a.TaskGroup
			return taskGroupParityAPI(id, "tg5b", 2), nil
		},
	)
	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent.Version)
	assert.Equal(t, 1, *sent.Version.Major)
	require.NotNil(t, sent.RunsOn)
	assert.Equal(t, []string{"Agent"}, *sent.RunsOn)
	require.NotNil(t, sent.Inputs, "an empty input list is sent as an empty list, not left out")
}

func TestUnitTaskGroup_Update_UnsetCommentIsNotSent(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	id := uuid.New()
	prior := taskGroupParityPrior(t, h, id, "tg6")
	plan := prior
	plan.Description = types.StringValue("changed")
	plan.Comment = types.StringUnknown()

	var sent *taskagent.TaskGroupUpdateParameter
	h.mock.EXPECT().UpdateTaskGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.UpdateTaskGroupArgs) (*taskagent.TaskGroup, error) {
			sent = a.TaskGroup
			return taskGroupParityAPI(id, "tg6", 2), nil
		},
	)
	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Nil(t, sent.Comment)
}

func TestUnitTaskGroup_Update_StaleRevisionIsRetriedOnce(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	id := uuid.New()
	prior := taskGroupParityPrior(t, h, id, "tg7")
	plan := prior
	plan.Description = types.StringValue("changed")

	stale := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusBadRequest), Message: converter.String("stale revision")}
	var revisions []int
	h.mock.EXPECT().UpdateTaskGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.UpdateTaskGroupArgs) (*taskagent.TaskGroup, error) {
			revisions = append(revisions, *a.TaskGroup.Revision)
			if len(revisions) == 1 {
				return nil, stale
			}
			return taskGroupParityAPI(id, "tg7", 4), nil
		},
	).Times(2)
	h.mock.EXPECT().GetTaskGroups(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskGroup{*taskGroupParityAPI(id, "tg7", 3)}, nil)

	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []int{1, 3}, revisions)
}

func TestUnitTaskGroup_Update_OnlyDeleteCommentChangedWritesNothing(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	prior := taskGroupParityPrior(t, h, uuid.New(), "tg8")
	plan := prior
	plan.DeleteComment = types.StringValue("removing")
	plan.ModifiedOn = types.StringUnknown() // the framework marks unset computed attributes unknown
	plan.Revision = types.Int64Unknown()
	// no UpdateTaskGroup expectation: gomock fails the test on an unexpected call

	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got taskGroupModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "removing", got.DeleteComment.ValueString())
	assert.Equal(t, int64(1), got.Revision.ValueInt64(), "state keeps the stored revision")
}

func TestUnitTaskGroup_Delete_SendsTheCommentOnlyWhenSet(t *testing.T) {
	cases := map[string]struct {
		comment types.String
		want    *string
	}{
		"set":   {types.StringValue("retired"), converter.String("retired")},
		"empty": {types.StringValue(""), nil},
		"null":  {types.StringNull(), nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newTaskGroupParityHarness(t)
			id := uuid.New()
			prior := taskGroupParityPrior(t, h, id, "tg9")
			prior.DeleteComment = tc.comment
			var got taskagent.DeleteTaskGroupArgs
			h.mock.EXPECT().DeleteTaskGroup(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, a taskagent.DeleteTaskGroupArgs) error {
					got = a
					return nil
				},
			)
			resp := &resource.DeleteResponse{}
			h.r.Delete(context.Background(), resource.DeleteRequest{State: h.state(t, prior)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, tc.want, got.Comment)
			assert.Equal(t, id, *got.TaskGroupId)
		})
	}
}

func TestUnitTaskGroup_ImportState(t *testing.T) {
	ctx := context.Background()
	projectID := uuid.New()
	tgID := uuid.New()

	run := func(h taskGroupParityHarness, importID string) (*resource.ImportStateResponse, taskGroupModel) {
		// the framework hands import a state that is null of the schema's type
		resp := &resource.ImportStateResponse{State: tfsdk.State{
			Schema: h.schema.Schema,
			Raw:    tftypes.NewValue(h.schema.Schema.Type().TerraformType(ctx), nil),
		}}
		h.r.ImportState(ctx, resource.ImportStateRequest{ID: importID}, resp)
		var m taskGroupModel
		if !resp.Diagnostics.HasError() {
			var pid, id types.String
			require.False(t, resp.State.GetAttribute(ctx, path.Root("project_id"), &pid).HasError())
			require.False(t, resp.State.GetAttribute(ctx, path.Root("id"), &id).HasError())
			m.ProjectID, m.ID = pid, id
		}
		return resp, m
	}

	t.Run("project id", func(t *testing.T) {
		h := newTaskGroupParityHarness(t)
		resp, m := run(h, projectID.String()+"/"+tgID.String())
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, projectID.String(), m.ProjectID.ValueString())
		assert.Equal(t, tgID.String(), m.ID.ValueString())
	})
	t.Run("project name is resolved to its id", func(t *testing.T) {
		h := newTaskGroupParityHarness(t)
		h.core.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(&core.TeamProject{Id: &projectID}, nil)
		resp, m := run(h, "Fabrikam/"+tgID.String())
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, projectID.String(), m.ProjectID.ValueString())
	})
	t.Run("project lookup failure", func(t *testing.T) {
		h := newTaskGroupParityHarness(t)
		h.core.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp, _ := run(h, "Fabrikam/"+tgID.String())
		assert.True(t, resp.Diagnostics.HasError())
	})
	for name, importID := range map[string]string{
		"no separator":        tgID.String(),
		"empty project":       "/" + tgID.String(),
		"task group not uuid": projectID.String() + "/not-a-uuid",
	} {
		t.Run(name, func(t *testing.T) {
			h := newTaskGroupParityHarness(t)
			resp, _ := run(h, importID)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestUnitTaskGroup_Schema_Validators(t *testing.T) {
	ctx := context.Background()
	r := NewTaskGroupResource()
	resp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, resp)
	attrs := resp.Schema.Attributes

	inputName := attrs["input"].(schema.ListNestedAttribute).NestedObject.Attributes["name"].(schema.StringAttribute)
	validation := attrs["input"].(schema.ListNestedAttribute).NestedObject.Attributes["validation"].(schema.SingleNestedAttribute)
	cases := map[string][]validator.String{
		"category":                    attrs["category"].(schema.StringAttribute).Validators,
		"friendly_name":               attrs["friendly_name"].(schema.StringAttribute).Validators,
		"input.name":                  inputName.Validators,
		"input.validation.expression": validation.Attributes["expression"].(schema.StringAttribute).Validators,
	}
	for name, validators := range cases {
		t.Run(name, func(t *testing.T) {
			require.NotEmpty(t, validators, "the not-blank constraint of provider 2.0.2 is back")
			for value, wantErr := range map[string]bool{"x": false, "a b": false, "": true, "   ": true, "\t\n": true} {
				req := validator.StringRequest{Path: path.Root(name), ConfigValue: types.StringValue(value)}
				var vr validator.StringResponse
				for _, v := range validators {
					v.ValidateString(ctx, req, &vr)
				}
				assert.Equal(t, wantErr, vr.Diagnostics.HasError(), "value %q", value)
			}
		})
	}
}

func TestUnitTaskGroupDataSource_Schema_IDValidator(t *testing.T) {
	ctx := context.Background()
	resp := &datasource.SchemaResponse{}
	NewTaskGroupDataSource().Schema(ctx, datasource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError())
	validators := resp.Schema.Attributes["id"].(dsschema.StringAttribute).Validators
	require.NotEmpty(t, validators)
	for value, wantErr := range map[string]bool{
		uuid.NewString(): false, "": true, "not-a-uuid": true, "3dc37e79": true,
	} {
		var vr validator.StringResponse
		for _, v := range validators {
			v.ValidateString(ctx, validator.StringRequest{Path: path.Root("id"), ConfigValue: types.StringValue(value)}, &vr)
		}
		assert.Equal(t, wantErr, vr.Diagnostics.HasError(), "value %q", value)
	}
}

func TestUnitTaskGroup_Extras_FromAPI(t *testing.T) {
	tg := taskGroupParityAPI(uuid.New(), "e1", 3)
	tg.Comment = converter.String("c")
	tg.ContentsUploaded = converter.Bool(true)
	tg.ContributionIdentifier = converter.String("pub.ext")
	tg.ContributionVersion = converter.String("1.2.3")
	tg.Deleted = converter.Bool(true)
	tg.Deprecated = converter.Bool(true)
	tg.Disabled = converter.Bool(true)
	tg.HelpMarkDown = converter.String("# help")
	tg.HelpUrl = converter.String("https://example.invalid/help")
	tg.HostType = converter.String("agent")
	tg.MinimumAgentVersion = converter.String("2.100.0")
	tg.Demands = &[]interface{}{"npm", "node.js"}
	tg.Execution = &map[string]interface{}{"Node": map[string]interface{}{"target": "x.js"}}
	tg.AgentExecution = &taskagent.TaskExecution{PlatformInstructions: &map[string]map[string]string{"node": {"script": "a.js"}}}
	tg.Groups = &[]taskagent.TaskGroupDefinition{{Name: converter.String("advanced")}}
	tg.DataSourceBindings = &[]taskagent.DataSourceBinding{{DataSourceName: converter.String("ds")}}

	got, diags := taskGroupExtrasFrom(tg)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, "c", got.Comment.ValueString())
	assert.True(t, got.ContentsUploaded.ValueBool() && got.Deleted.ValueBool() && got.Deprecated.ValueBool() && got.Disabled.ValueBool())
	assert.Equal(t, "pub.ext", got.ContributionIdentifier.ValueString())
	assert.Equal(t, "1.2.3", got.ContributionVersion.ValueString())
	assert.Equal(t, "# help", got.HelpMarkdown.ValueString())
	assert.Equal(t, "https://example.invalid/help", got.HelpURL.ValueString())
	assert.Equal(t, "agent", got.HostType.ValueString())
	assert.Equal(t, "2.100.0", got.MinimumAgentVersion.ValueString())
	assert.JSONEq(t, `["npm","node.js"]`, got.Demands.ValueString())
	assert.JSONEq(t, `{"Node":{"target":"x.js"}}`, got.Execution.ValueString())
	assert.JSONEq(t, `{"platformInstructions":{"node":{"script":"a.js"}}}`, got.AgentExecution.ValueString())
	assert.JSONEq(t, `[{"name":"advanced"}]`, got.Groups.ValueString())
	assert.JSONEq(t, `[{"dataSourceName":"ds"}]`, got.DataSourceBindings.ValueString())
	assert.Equal(t, "Owner Person", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-07-02T12:41:08Z", got.CreatedOn.ValueString())
}

func TestUnitTaskGroup_Extras_AbsentFieldsAreEmptyNotNull(t *testing.T) {
	got, diags := taskGroupExtrasFrom(&taskagent.TaskGroup{})
	require.False(t, diags.HasError())
	for name, v := range map[string]types.String{
		"comment": got.Comment, "created_by": got.CreatedBy, "created_on": got.CreatedOn, "modified_by": got.ModifiedBy,
		"modified_on": got.ModifiedOn, "demands": got.Demands, "execution": got.Execution, "agent_execution": got.AgentExecution,
		"groups": got.Groups, "data_source_bindings": got.DataSourceBindings, "help_url": got.HelpURL,
	} {
		assert.False(t, v.IsNull() || v.IsUnknown(), name)
		assert.Equal(t, "", v.ValueString(), name)
	}
	assert.False(t, got.Deleted.IsNull() || got.Deleted.ValueBool())
}

func TestUnitTaskGroup_InputValidation_RoundTrips(t *testing.T) {
	ctx := context.Background()
	tg := taskGroupParityAPI(uuid.New(), "v1", 1)
	tg.Inputs = &[]taskagent.TaskInputDefinition{
		{Name: converter.String("with"), Label: converter.String("L"), Validation: &distributedtaskcommon.TaskInputValidation{
			Expression: converter.String("isUrl(value)"), Message: converter.String("must be a URL"),
		}},
		{Name: converter.String("without"), Label: converter.String("L")},
	}

	var model taskGroupModel
	require.False(t, flattenTaskGroupFramework(ctx, &model, tg).HasError())

	var inputs []inputModel
	require.False(t, model.Input.ElementsAs(ctx, &inputs, false).HasError())
	require.Len(t, inputs, 2)
	var v inputValidationModel
	require.False(t, inputs[0].Validation.As(ctx, &v, basetypesObjectAsOptions()).HasError())
	assert.Equal(t, "isUrl(value)", v.Expression.ValueString())
	assert.Equal(t, "must be a URL", v.Message.ValueString())
	assert.True(t, inputs[1].Validation.IsNull())

	expanded, diags := expandInputsFramework(ctx, model.Input)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, "isUrl(value)", *expanded[0].Validation.Expression)
	assert.Equal(t, "must be a URL", *expanded[0].Validation.Message)
	assert.Nil(t, expanded[1].Validation)
}

func TestUnitTaskGroupDataSource_Read_ExposesTheReadOnlyAttributes(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	id := uuid.New()
	tg := taskGroupParityAPI(id, "d1", 2)
	tg.Comment = converter.String("last note")
	tg.Demands = &[]interface{}{"npm"}
	mock.EXPECT().GetTaskGroups(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskGroup{*tg}, nil)

	d := &TaskGroupDataSource{client: &client.AggregatedClient{TaskAgentClient: mock, Ctx: ctx}}
	sch := datasource.SchemaResponse{}
	d.Schema(ctx, datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)

	cfg := tfsdk.Config{Schema: sch.Schema, Raw: dataSourceConfigRaw(t, sch, id.String())}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema}}
	d.Read(ctx, datasource.ReadRequest{Config: cfg}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got taskGroupDataModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, "last note", got.Comment.ValueString())
	assert.Equal(t, "Owner Person", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-07-03T09:00:01Z", got.ModifiedOn.ValueString())
	assert.JSONEq(t, `["npm"]`, got.Demands.ValueString())
	assert.False(t, got.Deleted.IsNull() || got.Deleted.ValueBool())
}

func basetypesObjectAsOptions() basetypes.ObjectAsOptions { return basetypes.ObjectAsOptions{} }

// dataSourceConfigRaw builds the raw config of the task group data source for a given id.
func dataSourceConfigRaw(t *testing.T, sch datasource.SchemaResponse, id string) tftypes.Value {
	t.Helper()
	objType, ok := sch.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	require.True(t, ok)
	vals := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	vals["id"] = tftypes.NewValue(tftypes.String, id)
	vals["project_id"] = tftypes.NewValue(tftypes.String, uuid.NewString())
	return tftypes.NewValue(objType, vals)
}

func TestUnitTaskGroup_ModifyPlan(t *testing.T) {
	ctx := context.Background()
	h := newTaskGroupParityHarness(t)
	prior := taskGroupParityPrior(t, h, uuid.New(), "mp")

	// What the framework hands over for an unchanged configuration that leaves
	// version out: the nested list proposed as null, every unset computed
	// attribute marked unknown.
	marked := prior
	marked.Version = types.ListUnknown(types.ObjectType{AttrTypes: versionAttrTypes()})
	marked.Revision = types.Int64Unknown()
	marked.ModifiedOn = types.StringUnknown()
	marked.Comment = types.StringUnknown()
	// ...and the Optional+Computed members of the configured elements unknown too.
	var markedTasks []taskStepModel
	require.False(t, prior.Task.ElementsAs(ctx, &markedTasks, false).HasError())
	markedTasks[0].Inputs = types.MapUnknown(types.StringType)
	markedTasks[0].Environment = types.MapUnknown(types.StringType)
	var markedTaskList types.List
	markedTaskList, _ = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: taskAttrTypes()}, markedTasks)
	marked.Task = markedTaskList

	run := func(plan taskGroupModel) (*resource.ModifyPlanResponse, taskGroupModel) {
		resp := &resource.ModifyPlanResponse{Plan: h.plan(t, plan)}
		h.r.ModifyPlan(ctx, resource.ModifyPlanRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
		var got taskGroupModel
		require.False(t, resp.Plan.Get(ctx, &got).HasError())
		return resp, got
	}

	t.Run("nothing changed: the plan is the state", func(t *testing.T) {
		resp, got := run(marked)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, got.Revision.Equal(prior.Revision))
		assert.True(t, got.ModifiedOn.Equal(prior.ModifiedOn))
		assert.True(t, got.Version.Equal(prior.Version))
		assert.True(t, got.Comment.Equal(prior.Comment))
		assert.True(t, got.Task.Equal(prior.Task), "unknown members of a configured element are not a change")
	})
	t.Run("only delete_comment changed: the plan is the state with it", func(t *testing.T) {
		plan := marked
		plan.DeleteComment = types.StringValue("bye")
		_, got := run(plan)
		assert.Equal(t, "bye", got.DeleteComment.ValueString())
		assert.True(t, got.Revision.Equal(prior.Revision))
	})
	t.Run("a configured attribute changed: the plan is left alone", func(t *testing.T) {
		plan := marked
		plan.Description = types.StringValue("changed")
		_, got := run(plan)
		assert.True(t, got.Revision.IsUnknown(), "an update keeps its unknown computed attributes")
		assert.Equal(t, "changed", got.Description.ValueString())
	})
	t.Run("a changed task is a change", func(t *testing.T) {
		plan := marked
		markedTasks[0].DisplayName = types.StringValue("Renamed")
		plan.Task, _ = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: taskAttrTypes()}, markedTasks)
		_, got := run(plan)
		assert.True(t, got.Revision.IsUnknown())
	})
	t.Run("a new comment is a change", func(t *testing.T) {
		plan := marked
		plan.Comment = types.StringValue("new note")
		_, got := run(plan)
		assert.True(t, got.Revision.IsUnknown())
	})
	t.Run("create is left alone", func(t *testing.T) {
		plan := taskGroupParityModel(t, "mp2")
		resp := &resource.ModifyPlanResponse{Plan: h.plan(t, plan)}
		h.r.ModifyPlan(ctx, resource.ModifyPlanRequest{
			Plan:  h.plan(t, plan),
			State: tfsdk.State{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(ctx), nil)},
		}, resp)
		require.False(t, resp.Diagnostics.HasError())
		var got taskGroupModel
		require.False(t, resp.Plan.Get(ctx, &got).HasError())
		assert.True(t, got.ID.IsUnknown())
	})
}
