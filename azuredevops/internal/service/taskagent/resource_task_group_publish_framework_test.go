//go:build all || resource_task_group_framework

package taskagent

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// taskGroupPublishPreviewAPI is a preview version 2.1.0 of a task group, as the service reports it.
func taskGroupPublishPreviewAPI(id uuid.UUID, name string, preview bool) *taskagent.TaskGroup {
	tg := taskGroupParityAPI(id, name, 2)
	tg.Version = &taskagent.TaskVersion{Major: converter.Int(2), Minor: converter.Int(1), Patch: converter.Int(0), IsTest: converter.Bool(false)}
	tg.Preview = converter.Bool(preview)
	return tg
}

func taskGroupPublishPriorPreview(t *testing.T, h taskGroupParityHarness, id uuid.UUID) taskGroupModel {
	t.Helper()
	m := taskGroupParityModel(t, "pub")
	diags := flattenTaskGroupResource(context.Background(), &m, taskGroupPublishPreviewAPI(id, "pub", true))
	require.False(t, diags.HasError(), "%v", diags)
	return m
}

func TestUnitTaskGroupPublish_Create_DraftSendsTheParentDefinition(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	id, parent := uuid.New(), uuid.New()
	var sent *taskagent.TaskGroupCreateParameter
	h.mock.EXPECT().AddTaskGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.AddTaskGroupArgs) (*taskagent.TaskGroup, error) {
			sent = a.TaskGroup
			tg := taskGroupParityAPI(id, "draft", 1)
			tg.ParentDefinitionId = &parent
			return tg, nil
		},
	)
	plan := taskGroupParityModel(t, "draft")
	plan.ParentDefinitionID = types.StringValue(parent.String())

	resp, got := h.create(t, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, sent.ParentDefinitionId)
	assert.Equal(t, parent, *sent.ParentDefinitionId)
	assert.Equal(t, parent.String(), got.ParentDefinitionID.ValueString())
}

func TestUnitTaskGroupPublish_Create_WithoutParentSendsNone(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	var sent *taskagent.TaskGroupCreateParameter
	h.mock.EXPECT().AddTaskGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.AddTaskGroupArgs) (*taskagent.TaskGroup, error) {
			sent = a.TaskGroup
			return taskGroupParityAPI(uuid.New(), "plain", 1), nil
		},
	)
	resp, got := h.create(t, taskGroupParityModel(t, "plain"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Nil(t, sent.ParentDefinitionId)
	assert.Equal(t, "", got.ParentDefinitionID.ValueString())
}

func TestUnitTaskGroupPublish_Create_RejectsAParentThatIsNotAUUID(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	plan := taskGroupParityModel(t, "bad")
	plan.ParentDefinitionID = types.StringValue("not-a-uuid")
	resp, _ := h.create(t, plan)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitTaskGroupPublish_Schema_ParentValidator(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	attr := h.schema.Schema.Attributes["parent_definition_id"]
	assert.True(t, attr.IsOptional() && attr.IsComputed())
	ctx := context.Background()
	for value, wantErr := range map[string]bool{uuid.NewString(): false, "": true, "x": true} {
		var vr validator.StringResponse
		for _, v := range h.schema.Schema.Attributes["parent_definition_id"].(schema.StringAttribute).Validators {
			v.ValidateString(ctx, validator.StringRequest{Path: path.Root("parent_definition_id"), ConfigValue: types.StringValue(value)}, &vr)
		}
		assert.Equal(t, wantErr, vr.Diagnostics.HasError(), "value %q", value)
	}
}

func TestUnitTaskGroupPublish_Update_PublishesThePreviewAndBuildsStateFromTheResponse(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	id := uuid.New()
	prior := taskGroupPublishPriorPreview(t, h, id)
	require.True(t, prior.Preview.ValueBool())

	plan := prior
	plan.Preview = types.BoolValue(false)
	plan.DisablePriorVersions = types.BoolValue(true)
	plan.ModifiedOn = types.StringUnknown()
	plan.Revision = types.Int64Unknown()

	var sent *taskagent.TaskGroupPublishPreviewParameter
	h.mock.EXPECT().PublishPreviewTaskGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.PublishPreviewTaskGroupArgs) (*[]taskagent.TaskGroup, error) {
			sent = a.TaskGroup
			assert.Equal(t, id, *a.TaskGroupId)
			published := taskGroupPublishPreviewAPI(id, "pub", false)
			published.Revision = converter.Int(3)
			older := taskGroupParityAPI(id, "pub", 1) // the earlier major version comes back too
			return &[]taskagent.TaskGroup{*older, *published}, nil
		},
	)

	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.False(t, *sent.Preview)
	assert.Equal(t, 2, *sent.Revision, "the revision of the preview as stored")
	assert.Equal(t, 2, *sent.Version.Major)
	assert.Equal(t, 1, *sent.Version.Minor)
	assert.True(t, *sent.DisablePriorVersions)
	assert.Nil(t, sent.Comment)

	var got taskGroupModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Preview.ValueBool())
	assert.Equal(t, int64(3), got.Revision.ValueInt64())
	assert.True(t, got.DisablePriorVersions.ValueBool())
}

func TestUnitTaskGroupPublish_Update_ResponseWithoutThePublishedVersionIsAnError(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	id := uuid.New()
	prior := taskGroupPublishPriorPreview(t, h, id)
	plan := prior
	plan.Preview = types.BoolValue(false)
	plan.Revision = types.Int64Unknown()

	h.mock.EXPECT().PublishPreviewTaskGroup(gomock.Any(), gomock.Any()).Return(
		&[]taskagent.TaskGroup{*taskGroupParityAPI(id, "pub", 1)}, nil,
	)

	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitTaskGroupPublish_Update_PublishFailureIsReturned(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	prior := taskGroupPublishPriorPreview(t, h, uuid.New())
	plan := prior
	plan.Preview = types.BoolValue(false)
	h.mock.EXPECT().PublishPreviewTaskGroup(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)

	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), assert.AnError.Error())
}

func TestUnitTaskGroupPublish_Update_PublishWithAChangeIsRefused(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	prior := taskGroupPublishPriorPreview(t, h, uuid.New())
	plan := prior
	plan.Preview = types.BoolValue(false)
	plan.Description = types.StringValue("changed")
	// no service call expected

	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitTaskGroupPublish_Update_UnsetPreviewKeepsThePreviewAndWritesNothingForDisablePriorVersions(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	prior := taskGroupPublishPriorPreview(t, h, uuid.New())
	plan := prior
	plan.DisablePriorVersions = types.BoolValue(true)
	plan.Revision = types.Int64Unknown()
	// no service call expected

	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got taskGroupModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.Preview.ValueBool())
	assert.True(t, got.DisablePriorVersions.ValueBool())
}

func TestUnitTaskGroupPublish_ModifyPlan(t *testing.T) {
	ctx := context.Background()
	h := newTaskGroupParityHarness(t)
	preview := taskGroupPublishPriorPreview(t, h, uuid.New())
	published := taskGroupParityPrior(t, h, uuid.New(), "pub")
	nullState := tfsdk.State{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(ctx), nil)}

	run := func(plan taskGroupModel, state tfsdk.State) (*resource.ModifyPlanResponse, taskGroupModel) {
		resp := &resource.ModifyPlanResponse{Plan: h.plan(t, plan)}
		h.r.ModifyPlan(ctx, resource.ModifyPlanRequest{Plan: h.plan(t, plan), State: state}, resp)
		var got taskGroupModel
		require.False(t, resp.Plan.Get(ctx, &got).HasError())
		return resp, got
	}

	t.Run("a new task group cannot ask for a preview", func(t *testing.T) {
		plan := taskGroupParityModel(t, "n")
		plan.Preview = types.BoolValue(true)
		resp, _ := run(plan, nullState)
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("a published task group cannot be set to a preview", func(t *testing.T) {
		plan := published
		plan.Preview = types.BoolValue(true)
		resp, _ := run(plan, h.state(t, published))
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("a preview that stays a preview is fine", func(t *testing.T) {
		plan := preview
		plan.Preview = types.BoolValue(true)
		resp, _ := run(plan, h.state(t, preview))
		assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
	t.Run("publishing keeps the planned preview flag", func(t *testing.T) {
		plan := preview
		plan.Preview = types.BoolValue(false)
		plan.Revision = types.Int64Unknown()
		resp, got := run(plan, h.state(t, preview))
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.False(t, got.Preview.ValueBool(), "the plan must not be reset to the stored preview")
		assert.True(t, got.Revision.IsUnknown())
	})
	t.Run("another parent is a change", func(t *testing.T) {
		plan := published
		plan.ParentDefinitionID = types.StringValue(uuid.NewString())
		plan.Revision = types.Int64Unknown()
		_, got := run(plan, h.state(t, published))
		assert.Equal(t, plan.ParentDefinitionID.ValueString(), got.ParentDefinitionID.ValueString(), "the plan keeps the configured parent")
		assert.True(t, got.Revision.IsUnknown())
	})
	t.Run("disable_prior_versions alone is carried into the plan", func(t *testing.T) {
		plan := published
		plan.DisablePriorVersions = types.BoolValue(true)
		plan.Revision = types.Int64Unknown()
		_, got := run(plan, h.state(t, published))
		assert.True(t, got.DisablePriorVersions.ValueBool())
		assert.True(t, got.Revision.Equal(published.Revision))
	})
}

func taskGroupPublishDataSource(t *testing.T, groups []taskagent.TaskGroup, listErr error) (*TaskGroupDataSource, *azdosdkmocks.MockTaskagentClient, datasource.SchemaResponse) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	if listErr != nil || groups != nil {
		mock.EXPECT().GetTaskGroups(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a taskagent.GetTaskGroupsArgs) (*[]taskagent.TaskGroup, error) {
				if a.TaskGroupId != nil {
					for _, g := range groups {
						if *g.Id == *a.TaskGroupId && g.ParentDefinitionId == nil {
							return &[]taskagent.TaskGroup{g}, nil
						}
					}
				}
				if listErr != nil {
					return nil, listErr
				}
				return &groups, nil
			},
		).AnyTimes()
	}
	d := &TaskGroupDataSource{client: &client.AggregatedClient{TaskAgentClient: mock, Ctx: context.Background()}}
	sch := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)
	return d, mock, sch
}

func taskGroupPublishDataConfig(t *testing.T, sch datasource.SchemaResponse, id, name string) tfsdk.Config {
	t.Helper()
	objType := sch.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for attrName, typ := range objType.AttributeTypes {
		vals[attrName] = tftypes.NewValue(typ, nil)
	}
	if id != "" {
		vals["id"] = tftypes.NewValue(tftypes.String, id)
	}
	if name != "" {
		vals["name"] = tftypes.NewValue(tftypes.String, name)
	}
	vals["project_id"] = tftypes.NewValue(tftypes.String, uuid.NewString())
	return tfsdk.Config{Schema: sch.Schema, Raw: tftypes.NewValue(objType, vals)}
}

func TestUnitTaskGroupPublish_DataSource_FindsAGroupByName(t *testing.T) {
	ctx := context.Background()
	wanted, other, parent := uuid.New(), uuid.New(), uuid.New()
	draft := taskGroupParityAPI(uuid.New(), "wanted", 1)
	draft.ParentDefinitionId = &parent
	older := taskGroupParityAPI(wanted, "wanted", 1)
	d, _, sch := taskGroupPublishDataSource(t, []taskagent.TaskGroup{*draft, *taskGroupParityAPI(other, "other", 1), *taskGroupPublishPreviewAPI(wanted, "wanted", true), *older}, nil)

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema}}
	d.Read(ctx, datasource.ReadRequest{Config: taskGroupPublishDataConfig(t, sch, "", "wanted")}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got taskGroupDataModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, wanted.String(), got.ID.ValueString())
	assert.Equal(t, "wanted", got.Name.ValueString())
}

func TestUnitTaskGroupPublish_DataSource_NameErrors(t *testing.T) {
	ctx := context.Background()
	a, b := uuid.New(), uuid.New()
	groups := []taskagent.TaskGroup{*taskGroupParityAPI(a, "dup", 1), *taskGroupParityAPI(b, "dup", 1)}

	cases := map[string]struct {
		groups  []taskagent.TaskGroup
		listErr error
		name    string
	}{
		"no match":      {groups: groups, name: "absent"},
		"ambiguous":     {groups: groups, name: "dup"},
		"listing fails": {listErr: assert.AnError, name: "dup"},
	}
	for label, tc := range cases {
		t.Run(label, func(t *testing.T) {
			d, _, sch := taskGroupPublishDataSource(t, tc.groups, tc.listErr)
			resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema}}
			d.Read(ctx, datasource.ReadRequest{Config: taskGroupPublishDataConfig(t, sch, "", tc.name)}, resp)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestUnitTaskGroupPublish_DataSource_SchemaValidators(t *testing.T) {
	ctx := context.Background()
	resp := &datasource.SchemaResponse{}
	NewTaskGroupDataSource().Schema(ctx, datasource.SchemaRequest{}, resp)
	attrs := resp.Schema.Attributes

	for _, name := range []string{"id", "name"} {
		attr := attrs[name].(dsschema.StringAttribute)
		assert.True(t, attr.Optional && attr.Computed, "%s is Optional and Computed", name)
	}
	projectID := attrs["project_id"].(dsschema.StringAttribute)
	require.True(t, projectID.Required)
	for value, wantErr := range map[string]bool{uuid.NewString(): false, "": true, "not-a-uuid": true} {
		var vr validator.StringResponse
		for _, v := range projectID.Validators {
			v.ValidateString(ctx, validator.StringRequest{Path: path.Root("project_id"), ConfigValue: types.StringValue(value)}, &vr)
		}
		assert.Equal(t, wantErr, vr.Diagnostics.HasError(), "project_id %q", value)
	}
	nameAttr := attrs["name"].(dsschema.StringAttribute)
	for value, wantErr := range map[string]bool{"x": false, "": true, "  ": true} {
		var vr validator.StringResponse
		for _, v := range nameAttr.Validators {
			v.ValidateString(ctx, validator.StringRequest{Path: path.Root("name"), ConfigValue: types.StringValue(value)}, &vr)
		}
		assert.Equal(t, wantErr, vr.Diagnostics.HasError(), "name %q", value)
	}
}

func TestUnitTaskGroupPublish_DataSource_ExactlyOneOfIDAndName(t *testing.T) {
	ctx := context.Background()
	d, _, sch := taskGroupPublishDataSource(t, nil, nil)
	validators := d.ConfigValidators(ctx)
	require.Len(t, validators, 1)

	for label, tc := range map[string]struct {
		id, name string
		wantErr  bool
	}{
		"id only":   {id: uuid.NewString()},
		"name only": {name: "x"},
		"both":      {id: uuid.NewString(), name: "x", wantErr: true},
		"neither":   {wantErr: true},
	} {
		t.Run(label, func(t *testing.T) {
			resp := &datasource.ValidateConfigResponse{}
			validators[0].ValidateDataSource(ctx, datasource.ValidateConfigRequest{Config: taskGroupPublishDataConfig(t, sch, tc.id, tc.name)}, resp)
			assert.Equal(t, tc.wantErr, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}
