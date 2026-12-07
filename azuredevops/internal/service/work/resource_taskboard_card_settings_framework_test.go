//go:build all || work

package work

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	taskboardCardSettingsTestProjectID = "6ddb680c-093d-4953-9561-2266eb7af800"
	taskboardCardSettingsTestTeamID    = "11111111-2222-3333-4444-555555555555"
)

var taskboardCardSettingsFieldObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"work_item_type":   types.StringType,
	"field_identifier": types.StringType,
	"display_format":   types.StringType,
}}

func taskboardCardSettingsTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewTaskboardCardSettingsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func taskboardCardSettingsTestCards(t *testing.T, fields ...taskboardCardSettingsFieldModel) types.List {
	t.Helper()
	list, diags := types.ListValueFrom(context.Background(), taskboardCardSettingsFieldObjectType, fields)
	require.False(t, diags.HasError(), "%v", diags)
	return list
}

func taskboardCardSettingsTestField(workItemType, field, format string) taskboardCardSettingsFieldModel {
	m := taskboardCardSettingsFieldModel{
		WorkItemType:    types.StringValue(workItemType),
		FieldIdentifier: types.StringValue(field),
		DisplayFormat:   types.StringNull(),
	}
	if format != "" {
		m.DisplayFormat = types.StringValue(format)
	}
	return m
}

func taskboardCardSettingsTestModel(t *testing.T, fields ...taskboardCardSettingsFieldModel) taskboardCardSettingsModel {
	t.Helper()
	return taskboardCardSettingsModel{
		ID:        types.StringUnknown(),
		ProjectID: types.StringValue(taskboardCardSettingsTestProjectID),
		TeamID:    types.StringValue(taskboardCardSettingsTestTeamID),
		Cards:     taskboardCardSettingsTestCards(t, fields...),
	}
}

func taskboardCardSettingsTestPlan(t *testing.T, model taskboardCardSettingsModel) tfsdk.Plan {
	t.Helper()
	s := taskboardCardSettingsTestSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &model).HasError())
	return plan
}

func taskboardCardSettingsTestResource(mock *azdosdkmocks.MockWorkClient) *TaskboardCardSettingsResource {
	return &TaskboardCardSettingsResource{client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()}}
}

func taskboardCardSettingsTestEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	s := taskboardCardSettingsTestSchema(t).Schema
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

func TestTaskboardCardSettingsResource_Schema(t *testing.T) {
	s := taskboardCardSettingsTestSchema(t).Schema
	for _, n := range []string{"project_id", "team_id", "cards"} {
		require.Contains(t, s.Attributes, n)
		assert.True(t, s.Attributes[n].IsRequired(), n)
	}
	require.Contains(t, s.Attributes, "id")
	assert.True(t, s.Attributes["id"].IsComputed())
}

func TestTaskboardCardSettingsExpand_GroupsFieldsByWorkItemTypeKeepingOrder(t *testing.T) {
	cards := taskboardCardSettingsTestCards(
		t,
		taskboardCardSettingsTestField("Task", "System.Id", ""),
		taskboardCardSettingsTestField("Bug", "System.Title", ""),
		taskboardCardSettingsTestField("Task", "System.Title", ""),
		taskboardCardSettingsTestField("Task", "System.AssignedTo", "AvatarAndFullName"),
	)
	got, diags := taskboardCardSettingsExpand(context.Background(), cards)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, map[string][]adowork.FieldSetting{
		"Task": {
			{FieldIdentifier: converter.String("System.Id")},
			{FieldIdentifier: converter.String("System.Title")},
			{FieldIdentifier: converter.String("System.AssignedTo"), DisplayFormat: converter.String("AvatarAndFullName")},
		},
		"Bug": {{FieldIdentifier: converter.String("System.Title")}},
	}, got)
}

func TestTaskboardCardSettingsValidate(t *testing.T) {
	ok := []taskboardCardSettingsFieldModel{
		taskboardCardSettingsTestField("Task", "System.Title", ""),
		taskboardCardSettingsTestField("Task", "System.Id", ""),
		taskboardCardSettingsTestField("Bug", "System.Title", ""),
	}
	require.NoError(t, taskboardCardSettingsValidate(ok))

	noTitle := []taskboardCardSettingsFieldModel{
		taskboardCardSettingsTestField("Task", "System.Title", ""),
		taskboardCardSettingsTestField("Bug", "System.Id", ""),
	}
	err := taskboardCardSettingsValidate(noTitle)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"Bug"`)

	duplicate := []taskboardCardSettingsFieldModel{
		taskboardCardSettingsTestField("Task", "System.Title", ""),
		taskboardCardSettingsTestField("Task", "System.Title", ""),
	}
	err = taskboardCardSettingsValidate(duplicate)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "twice")

	// A value not known until apply is left to the service.
	unknown := []taskboardCardSettingsFieldModel{
		{WorkItemType: types.StringValue("Task"), FieldIdentifier: types.StringUnknown(), DisplayFormat: types.StringNull()},
	}
	require.NoError(t, taskboardCardSettingsValidate(unknown))
}

func TestTaskboardCardSettingsResource_ValidateConfig_RejectsACardWithoutATitle(t *testing.T) {
	s := taskboardCardSettingsTestSchema(t).Schema
	model := taskboardCardSettingsTestModel(t, taskboardCardSettingsTestField("Task", "System.Id", ""))
	model.ID = types.StringNull()
	cfg := tfsdk.Config{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	state := tfsdk.State{Schema: s, Raw: cfg.Raw}
	require.False(t, state.Set(context.Background(), &model).HasError())
	cfg.Raw = state.Raw

	var resp resource.ValidateConfigResponse
	taskboardCardSettingsTestResource(nil).ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: cfg}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "System.Title")
}

func TestTaskboardCardSettingsResource_Create_SendsTheSettingsAndStoresThePlan(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTaskboardCardSettings(gomock.Any(), adowork.UpdateTaskboardCardSettingsArgs{
		BoardCardSettingsToSave: &adowork.BoardCardSettings{Cards: &map[string][]adowork.FieldSetting{
			"Task": {
				{FieldIdentifier: converter.String("System.Title")},
				{FieldIdentifier: converter.String("System.AssignedTo"), DisplayFormat: converter.String("AvatarAndFullName")},
			},
		}},
		Project: converter.String(taskboardCardSettingsTestProjectID),
		Team:    converter.String(taskboardCardSettingsTestTeamID),
	}).Return(nil)

	plan := taskboardCardSettingsTestPlan(t, taskboardCardSettingsTestModel(
		t,
		taskboardCardSettingsTestField("Task", "System.Title", ""),
		taskboardCardSettingsTestField("Task", "System.AssignedTo", "AvatarAndFullName"),
	))
	resp := &resource.CreateResponse{State: taskboardCardSettingsTestEmptyState(t)}
	taskboardCardSettingsTestResource(mock).Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got taskboardCardSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, taskboardCardSettingsTestProjectID+"/"+taskboardCardSettingsTestTeamID, got.ID.ValueString())
	models, diags := taskboardCardSettingsModels(context.Background(), got.Cards)
	require.False(t, diags.HasError())
	require.Len(t, models, 2)
	assert.Equal(t, "AvatarAndFullName", models[1].DisplayFormat.ValueString())
	assert.True(t, models[0].DisplayFormat.IsNull())
}

func TestTaskboardCardSettingsResource_Create_APIErrorLeavesNoState(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTaskboardCardSettings(gomock.Any(), gomock.Any()).Return(errors.New("TF400898: refused"))

	plan := taskboardCardSettingsTestPlan(t, taskboardCardSettingsTestModel(t, taskboardCardSettingsTestField("Task", "System.Title", "")))
	resp := &resource.CreateResponse{State: taskboardCardSettingsTestEmptyState(t)}
	taskboardCardSettingsTestResource(mock).Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "TF400898")
	assert.True(t, resp.State.Raw.IsNull(), "a failed write must not leave state")
}

func TestTaskboardCardSettingsResource_Update_SendsTheNewSettings(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTaskboardCardSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.UpdateTaskboardCardSettingsArgs) error {
			cards := *args.BoardCardSettingsToSave.Cards
			require.Len(t, cards["Bug"], 2)
			assert.Equal(t, "Microsoft.VSTS.Common.Severity", *cards["Bug"][1].FieldIdentifier)
			return nil
		},
	)

	plan := taskboardCardSettingsTestPlan(t, taskboardCardSettingsTestModel(
		t,
		taskboardCardSettingsTestField("Bug", "System.Title", ""),
		taskboardCardSettingsTestField("Bug", "Microsoft.VSTS.Common.Severity", ""),
	))
	resp := &resource.UpdateResponse{State: taskboardCardSettingsTestEmptyState(t)}
	taskboardCardSettingsTestResource(mock).Update(context.Background(), resource.UpdateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, taskboardCardSettingsTestProjectID+"/"+taskboardCardSettingsTestTeamID, id.ValueString())
}

// A write-only resource calls the service on neither read nor delete: the mock
// has no expectation, so any call fails the test.
func TestTaskboardCardSettingsResource_ReadAndDeleteDoNotCallTheService(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	r := taskboardCardSettingsTestResource(mock)

	state := taskboardCardSettingsTestEmptyState(t)
	model := taskboardCardSettingsTestModel(t, taskboardCardSettingsTestField("Task", "System.Title", ""))
	model.ID = types.StringValue(taskboardCardSettingsID(taskboardCardSettingsTestProjectID, taskboardCardSettingsTestTeamID))
	require.False(t, state.Set(context.Background(), &model).HasError())

	readResp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, readResp)
	require.False(t, readResp.Diagnostics.HasError())
	assert.False(t, readResp.State.Raw.IsNull(), "read must keep the state")

	deleteResp := &resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, deleteResp)
	require.False(t, deleteResp.Diagnostics.HasError())
}
