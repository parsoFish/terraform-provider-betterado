//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	fieldTestRef     = "Custom.UnitField"
	fieldTestProject = "11111111-1111-1111-1111-111111111111"
)

func fieldTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewFieldResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() diagnostics: %v", resp.Diagnostics)
	return resp.Schema
}

func fieldTestResource(t *testing.T) (*FieldResource, *azdosdkmocks.MockWorkitemtrackingClient) {
	t.Helper()
	oldTimeout, oldInterval := fieldSettleTimeout, fieldSettleInterval
	fieldSettleTimeout, fieldSettleInterval = 200*time.Millisecond, time.Millisecond
	t.Cleanup(func() { fieldSettleTimeout, fieldSettleInterval = oldTimeout, oldInterval })

	mock := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
	agg := &client.AggregatedClient{WorkItemTrackingClient: mock, Ctx: context.Background()}
	return &FieldResource{client: agg}, mock
}

func fieldNullModel() fieldModel {
	opType := types.ObjectType{AttrTypes: operationAttrTypes}
	return fieldModel{
		ID: types.StringNull(), Name: types.StringNull(), ReferenceName: types.StringNull(),
		Type: types.StringNull(), Description: types.StringNull(), Usage: types.StringNull(),
		ReadOnly: types.BoolNull(), CanSortBy: types.BoolNull(), IsQueryable: types.BoolNull(),
		IsIdentity: types.BoolNull(), IsPicklist: types.BoolNull(), IsPicklistSuggested: types.BoolNull(),
		PicklistID: types.StringNull(), IsLocked: types.BoolNull(), IsDeleted: types.BoolNull(),
		ProjectID: types.StringNull(), URL: types.StringNull(), Restore: types.BoolNull(),
		SupportedOperations: types.ListNull(opType),
	}
}

// fieldCreatePlan is a plan for a create: what the config leaves open is unknown.
func fieldCreatePlan() fieldModel {
	m := fieldNullModel()
	m.ID = types.StringUnknown()
	m.Name = types.StringValue("Unit Field")
	m.ReferenceName = types.StringValue(fieldTestRef)
	m.Type = types.StringValue("string")
	m.Description = types.StringUnknown()
	m.Usage = types.StringUnknown()
	m.ReadOnly = types.BoolUnknown()
	m.CanSortBy = types.BoolUnknown()
	m.IsQueryable = types.BoolUnknown()
	m.IsIdentity = types.BoolUnknown()
	m.IsPicklist = types.BoolUnknown()
	m.IsPicklistSuggested = types.BoolUnknown()
	m.IsLocked = types.BoolUnknown()
	m.IsDeleted = types.BoolUnknown()
	m.URL = types.StringUnknown()
	m.SupportedOperations = types.ListUnknown(types.ObjectType{AttrTypes: operationAttrTypes})
	return m
}

func fieldRaw(t *testing.T, m fieldModel) tftypes.Value {
	t.Helper()
	s := fieldTestSchema(t)
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func fieldNullRaw(t *testing.T) tftypes.Value {
	s := fieldTestSchema(t)
	return tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
}

func fieldAPI(locked, deleted bool) *workitemtracking.WorkItemField2 {
	fieldType := workitemtracking.FieldTypeValues.String
	usage := workitemtracking.FieldUsageValues.WorkItem
	f := &workitemtracking.WorkItemField2{
		Name: converter.String("Unit Field"), ReferenceName: converter.String(fieldTestRef),
		Type: &fieldType, Usage: &usage, ReadOnly: converter.Bool(false), CanSortBy: converter.Bool(true),
		IsQueryable: converter.Bool(true), IsIdentity: converter.Bool(false), IsPicklist: converter.Bool(false),
		IsPicklistSuggested: converter.Bool(false), IsLocked: converter.Bool(locked),
		Url: converter.String("https://example.invalid/_apis/wit/fields/" + fieldTestRef),
		SupportedOperations: &[]workitemtracking.WorkItemFieldOperation{
			{Name: converter.String("="), ReferenceName: converter.String("SupportedOperations.Equals")},
		},
	}
	if deleted {
		f.IsDeleted = converter.Bool(true)
	}
	return f
}

func fieldNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("TF51535: Cannot find field")}
}

func fieldCreateRun(t *testing.T, r *FieldResource, plan fieldModel) (*resource.CreateResponse, fieldModel) {
	t.Helper()
	s := fieldTestSchema(t)
	req := resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: fieldRaw(t, plan)}}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: fieldNullRaw(t)}}
	r.Create(context.Background(), req, resp)
	var got fieldModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestFieldSchema_NewAttributes(t *testing.T) {
	s := fieldTestSchema(t)

	isDeleted, ok := s.Attributes["is_deleted"].(schema.BoolAttribute)
	require.True(t, ok)
	assert.True(t, isDeleted.Computed)
	assert.False(t, isDeleted.Optional)

	projectID, ok := s.Attributes["project_id"].(schema.StringAttribute)
	require.True(t, ok)
	assert.True(t, projectID.Optional)
	assert.False(t, projectID.Computed)
	assert.NotEmpty(t, projectID.Validators)
}

func TestFieldPicklistSuggested_ChangeForcesReplace(t *testing.T) {
	s := fieldTestSchema(t)
	attrSchema, ok := s.Attributes["is_picklist_suggested"].(schema.BoolAttribute)
	require.True(t, ok)

	run := func(state, plan types.Bool) bool {
		req := planmodifier.BoolRequest{StateValue: state, PlanValue: plan}
		resp := &planmodifier.BoolResponse{PlanValue: plan}
		for _, m := range attrSchema.PlanModifiers {
			req.PlanValue = resp.PlanValue
			m.PlanModifyBool(context.Background(), req, resp)
		}
		return resp.RequiresReplace
	}

	assert.True(t, run(types.BoolValue(false), types.BoolValue(true)), "a changed value replaces the field")
	assert.True(t, run(types.BoolValue(true), types.BoolValue(false)))
	assert.False(t, run(types.BoolValue(true), types.BoolValue(true)), "an unchanged value is not a replacement")
	assert.False(t, run(types.BoolValue(true), types.BoolUnknown()), "an unset value keeps the server's")
	assert.False(t, run(types.BoolNull(), types.BoolValue(true)), "a create is not a replacement")
}

func TestFieldIsDeletedPlanModifier(t *testing.T) {
	plan := func(state, planned types.Bool, stateRawNull bool) types.Bool {
		raw := tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{}}, map[string]tftypes.Value{})
		if stateRawNull {
			raw = tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{}}, nil)
		}
		req := planmodifier.BoolRequest{State: tfsdk.State{Raw: raw}, StateValue: state, PlanValue: planned}
		resp := &planmodifier.BoolResponse{PlanValue: planned}
		fieldIsDeletedPlanModifier{}.PlanModifyBool(context.Background(), req, resp)
		return resp.PlanValue
	}

	assert.Equal(t, types.BoolValue(false), plan(types.BoolValue(true), types.BoolValue(true), false), "a deleted field is planned back to false")
	assert.Equal(t, types.BoolValue(false), plan(types.BoolValue(true), types.BoolUnknown(), false))
	assert.Equal(t, types.BoolValue(false), plan(types.BoolValue(false), types.BoolUnknown(), false), "a live field keeps its value")
	assert.True(t, plan(types.BoolNull(), types.BoolUnknown(), false).IsUnknown(), "no prior value: left unknown")
	assert.True(t, plan(types.BoolNull(), types.BoolUnknown(), true).IsUnknown(), "a create: left unknown")
}

func TestFieldCreate_SendsProjectAndBuildsStateFromWriteResponse(t *testing.T) {
	r, mock := fieldTestResource(t)
	plan := fieldCreatePlan()
	plan.ProjectID = types.StringValue(fieldTestProject)

	// No GetWorkItemField is expected: a read straight after the write can be stale, so the
	// state comes from the create response and an unexpected GET fails the test.
	mock.EXPECT().CreateWorkItemField(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.CreateWorkItemFieldArgs) (*workitemtracking.WorkItemField2, error) {
			require.NotNil(t, args.Project)
			assert.Equal(t, fieldTestProject, *args.Project)
			assert.Equal(t, fieldTestRef, *args.WorkItemField.ReferenceName)
			assert.False(t, *args.WorkItemField.IsPicklistSuggested)
			return fieldAPI(false, false), nil
		},
	)

	resp, got := fieldCreateRun(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, fieldTestRef, got.ID.ValueString())
	assert.Equal(t, fieldTestProject, got.ProjectID.ValueString())
	assert.False(t, got.IsDeleted.ValueBool())
	assert.False(t, got.IsDeleted.IsNull())
	assert.Equal(t, "workItem", got.Usage.ValueString())
	assert.Len(t, got.SupportedOperations.Elements(), 1)
}

func TestFieldCreate_IncompleteWriteResponsePollsStaleRead(t *testing.T) {
	r, mock := fieldTestResource(t)

	incomplete := fieldAPI(false, false)
	incomplete.SupportedOperations = nil
	mock.EXPECT().CreateWorkItemField(gomock.Any(), gomock.Any()).Return(incomplete, nil)
	gomock.InOrder(
		mock.EXPECT().GetWorkItemField(gomock.Any(), gomock.Any()).Return(nil, fieldNotFound()),
		mock.EXPECT().GetWorkItemField(gomock.Any(), gomock.Any()).Return(fieldAPI(false, false), nil),
	)

	resp, got := fieldCreateRun(t, r, fieldCreatePlan())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, got.SupportedOperations.Elements(), 1)
}

func TestFieldCreate_PollTimesOutWithClearError(t *testing.T) {
	r, mock := fieldTestResource(t)

	incomplete := fieldAPI(false, false)
	incomplete.SupportedOperations = nil
	mock.EXPECT().CreateWorkItemField(gomock.Any(), gomock.Any()).Return(incomplete, nil)
	mock.EXPECT().GetWorkItemField(gomock.Any(), gomock.Any()).Return(nil, fieldNotFound()).MinTimes(1)

	resp, _ := fieldCreateRun(t, r, fieldCreatePlan())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not become readable")
}

func TestFieldCreate_PicklistSuggestedNotHonouredIsExplained(t *testing.T) {
	r, mock := fieldTestResource(t)
	plan := fieldCreatePlan()
	plan.IsPicklistSuggested = types.BoolValue(true)

	mock.EXPECT().CreateWorkItemField(gomock.Any(), gomock.Any()).Return(fieldAPI(false, false), nil)

	resp, _ := fieldCreateRun(t, r, plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "is_picklist_suggested is set by the picklist", resp.Diagnostics.Errors()[0].Summary())
}

func TestFieldCreate_RestoreUsesOrganizationScope(t *testing.T) {
	r, mock := fieldTestResource(t)
	plan := fieldCreatePlan()
	plan.Restore = types.BoolValue(true)
	plan.ProjectID = types.StringValue(fieldTestProject)

	mock.EXPECT().UpdateWorkItemField(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.UpdateWorkItemFieldArgs) (*workitemtracking.WorkItemField2, error) {
			assert.Nil(t, args.Project, "a project-scoped lookup does not find a field the project does not use yet")
			require.NotNil(t, args.Payload.IsDeleted)
			assert.False(t, *args.Payload.IsDeleted)
			return fieldAPI(false, false), nil
		},
	)

	resp, got := fieldCreateRun(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, fieldTestRef, got.ID.ValueString())
}

func TestFieldCreate_ErrorsAreReturned(t *testing.T) {
	r, mock := fieldTestResource(t)
	mock.EXPECT().CreateWorkItemField(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := fieldCreateRun(t, r, fieldCreatePlan())
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error creating field", resp.Diagnostics.Errors()[0].Summary())
}

func fieldStateModel(locked, deleted bool) fieldModel {
	m := fieldNullModel()
	m.ID = types.StringValue(fieldTestRef)
	m.Name = types.StringValue("Unit Field")
	m.ReferenceName = types.StringValue(fieldTestRef)
	m.Type = types.StringValue("string")
	m.Description = types.StringValue("")
	m.Usage = types.StringValue("workItem")
	m.ReadOnly = types.BoolValue(false)
	m.CanSortBy = types.BoolValue(true)
	m.IsQueryable = types.BoolValue(true)
	m.IsIdentity = types.BoolValue(false)
	m.IsPicklist = types.BoolValue(false)
	m.IsPicklistSuggested = types.BoolValue(false)
	m.IsLocked = types.BoolValue(locked)
	m.IsDeleted = types.BoolValue(deleted)
	m.URL = types.StringValue("https://example.invalid/_apis/wit/fields/" + fieldTestRef)
	m.SupportedOperations = types.ListValueMust(types.ObjectType{AttrTypes: operationAttrTypes}, []attr.Value{})
	return m
}

func fieldUpdateRun(t *testing.T, r *FieldResource, state, plan fieldModel) (*resource.UpdateResponse, fieldModel) {
	t.Helper()
	s := fieldTestSchema(t)
	req := resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: fieldRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: fieldRaw(t, state)},
	}
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: fieldRaw(t, state)}}
	r.Update(context.Background(), req, resp)
	var got fieldModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestFieldUpdate_LockUsesWriteResponseNotARead(t *testing.T) {
	r, mock := fieldTestResource(t)
	state := fieldStateModel(false, false)
	plan := fieldStateModel(true, false)

	mock.EXPECT().UpdateWorkItemField(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.UpdateWorkItemFieldArgs) (*workitemtracking.WorkItemField2, error) {
			assert.Equal(t, fieldTestRef, *args.FieldNameOrRefName)
			require.NotNil(t, args.Payload.IsLocked)
			assert.True(t, *args.Payload.IsLocked)
			assert.Nil(t, args.Payload.IsDeleted)
			return fieldAPI(true, false), nil
		},
	)

	resp, got := fieldUpdateRun(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.IsLocked.ValueBool())
}

func TestFieldUpdate_RestoresAFieldFoundDeleted(t *testing.T) {
	r, mock := fieldTestResource(t)
	state := fieldStateModel(false, true)
	plan := fieldStateModel(false, false)

	mock.EXPECT().UpdateWorkItemField(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.UpdateWorkItemFieldArgs) (*workitemtracking.WorkItemField2, error) {
			require.NotNil(t, args.Payload.IsDeleted)
			assert.False(t, *args.Payload.IsDeleted)
			assert.Nil(t, args.Payload.IsLocked)
			return fieldAPI(false, false), nil
		},
	)

	resp, got := fieldUpdateRun(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, got.IsDeleted.ValueBool())
}

func TestFieldUpdate_ErrorIsReturned(t *testing.T) {
	r, mock := fieldTestResource(t)
	mock.EXPECT().UpdateWorkItemField(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := fieldUpdateRun(t, r, fieldStateModel(false, false), fieldStateModel(true, false))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error updating field", resp.Diagnostics.Errors()[0].Summary())
}

func fieldReadRun(t *testing.T, r *FieldResource, state fieldModel) (*resource.ReadResponse, fieldModel) {
	t.Helper()
	s := fieldTestSchema(t)
	req := resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: fieldRaw(t, state)}}
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: fieldRaw(t, state)}}
	r.Read(context.Background(), req, resp)
	var got fieldModel
	if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestFieldRead_NotFoundRemovesResource(t *testing.T) {
	r, mock := fieldTestResource(t)
	mock.EXPECT().GetWorkItemField(gomock.Any(), gomock.Any()).Return(nil, fieldNotFound())
	resp, _ := fieldReadRun(t, r, fieldStateModel(false, false))
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means deleted outside Terraform")
}

func TestFieldRead_OtherErrorIsNotTreatedAsGone(t *testing.T) {
	r, mock := fieldTestResource(t)
	mock.EXPECT().GetWorkItemField(gomock.Any(), gomock.Any()).Return(nil, errors.New("not found in some other way: boom"))
	resp, _ := fieldReadRun(t, r, fieldStateModel(false, false))
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

func TestFieldRead_SurfacesSoftDeletedAndKeepsProject(t *testing.T) {
	r, mock := fieldTestResource(t)
	mock.EXPECT().GetWorkItemField(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetWorkItemFieldArgs) (*workitemtracking.WorkItemField2, error) {
			assert.Nil(t, args.Project)
			return fieldAPI(false, true), nil
		},
	)
	state := fieldStateModel(false, false)
	state.ProjectID = types.StringValue(fieldTestProject)

	resp, got := fieldReadRun(t, r, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.IsDeleted.ValueBool())
	assert.Equal(t, fieldTestProject, got.ProjectID.ValueString(), "the API does not echo the project")
}

func TestFieldImportState_ParsesProjectPrefix(t *testing.T) {
	s := fieldTestSchema(t)
	run := func(t *testing.T, id string) (*resource.ImportStateResponse, fieldModel) {
		r, mock := fieldTestResource(t)
		if id != "" && id != "bad/" && id != "not-a-uuid/Custom.X" {
			mock.EXPECT().GetWorkItemField(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args workitemtracking.GetWorkItemFieldArgs) (*workitemtracking.WorkItemField2, error) {
					assert.Equal(t, fieldTestRef, *args.FieldNameOrRefName)
					return fieldAPI(false, false), nil
				},
			)
		}
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: fieldNullRaw(t)}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		var got fieldModel
		if !resp.Diagnostics.HasError() {
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
		}
		return resp, got
	}

	t.Run("reference name only", func(t *testing.T) {
		resp, got := run(t, fieldTestRef)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, got.ProjectID.IsNull())
		assert.Equal(t, fieldTestRef, got.ID.ValueString())
	})
	t.Run("project and reference name", func(t *testing.T) {
		resp, got := run(t, fieldTestProject+"/"+fieldTestRef)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, fieldTestProject, got.ProjectID.ValueString())
		assert.Equal(t, fieldTestRef, got.ID.ValueString())
	})
	for _, id := range []string{"not-a-uuid/Custom.X", "bad/"} {
		t.Run("rejects "+id, func(t *testing.T) {
			resp, _ := run(t, id)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestFieldModifyPlan_PicklistSuggestedNeedsPicklist(t *testing.T) {
	s := fieldTestSchema(t)
	run := func(suggested types.Bool, picklist types.String) *resource.ModifyPlanResponse {
		m := fieldCreatePlan()
		m.IsPicklistSuggested = suggested
		m.PicklistID = picklist
		raw := fieldRaw(t, m)
		resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: s, Raw: raw}}
		(&FieldResource{}).ModifyPlan(context.Background(), resource.ModifyPlanRequest{
			Config: tfsdk.Config{Schema: s, Raw: raw},
			Plan:   tfsdk.Plan{Schema: s, Raw: raw},
		}, resp)
		return resp
	}

	assert.True(t, run(types.BoolValue(true), types.StringNull()).Diagnostics.HasError(), "true with no picklist can never apply")
	assert.False(t, run(types.BoolValue(true), types.StringValue(uuid.NewString())).Diagnostics.HasError())
	assert.False(t, run(types.BoolValue(true), types.StringUnknown()).Diagnostics.HasError(), "a picklist known only after apply")
	assert.False(t, run(types.BoolValue(false), types.StringNull()).Diagnostics.HasError())
	assert.False(t, run(types.BoolNull(), types.StringNull()).Diagnostics.HasError())
}

func TestFieldReferenceNameValidator(t *testing.T) {
	assert.True(t, referenceNameValidChars.MatchString("Custom.MyField"))
	for _, bad := range []string{"Custom-Field", "Custom:Field", "Custom/Field", "Custom Field,", "Custom$Field"} {
		assert.False(t, referenceNameValidChars.MatchString(bad), bad)
	}
}

// ── data source ───────────────────────────────────────────────────────────────

func fieldDataRun(t *testing.T, mock *azdosdkmocks.MockWorkitemtrackingClient, ref, project string) (*datasource.ReadResponse, fieldDataModel) {
	t.Helper()
	d := &FieldDataSource{client: &client.AggregatedClient{WorkItemTrackingClient: mock, Ctx: context.Background()}}
	var sResp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError())
	var s dsschema.Schema = sResp.Schema

	cfg := fieldDataModel{
		ID: types.StringNull(), ReferenceName: types.StringValue(ref), ProjectID: types.StringNull(),
		Name: types.StringNull(), Type: types.StringNull(), Description: types.StringNull(), Usage: types.StringNull(),
		ReadOnly: types.BoolNull(), CanSortBy: types.BoolNull(), IsQueryable: types.BoolNull(), IsIdentity: types.BoolNull(),
		IsPicklist: types.BoolNull(), IsPicklistSuggested: types.BoolNull(), PicklistID: types.StringNull(),
		IsLocked: types.BoolNull(), IsDeleted: types.BoolNull(), URL: types.StringNull(),
		SupportedOperations: types.ListNull(types.ObjectType{AttrTypes: operationAttrTypes}),
	}
	if project != "" {
		cfg.ProjectID = types.StringValue(project)
	}
	tmp := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, tmp.Set(context.Background(), &cfg).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tmp.Raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: tmp.Raw}}, resp)
	var got fieldDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestFieldDataSource_ReadsByReferenceName(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
	mock.EXPECT().GetWorkItemField(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetWorkItemFieldArgs) (*workitemtracking.WorkItemField2, error) {
			assert.Equal(t, "System.Title", *args.FieldNameOrRefName)
			require.NotNil(t, args.Project)
			assert.Equal(t, fieldTestProject, *args.Project)
			f := fieldAPI(false, false)
			f.ReferenceName = converter.String("System.Title")
			f.Name = converter.String("Title")
			return f, nil
		},
	)

	resp, got := fieldDataRun(t, mock, "System.Title", fieldTestProject)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "System.Title", got.ID.ValueString())
	assert.Equal(t, "Title", got.Name.ValueString())
	assert.Equal(t, "string", got.Type.ValueString())
	assert.False(t, got.IsDeleted.ValueBool())
	assert.True(t, got.PicklistID.IsNull())
	assert.Equal(t, fieldTestProject, got.ProjectID.ValueString())
	assert.Len(t, got.SupportedOperations.Elements(), 1)
}

func TestFieldDataSource_NotFoundIsAnError(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
	mock.EXPECT().GetWorkItemField(gomock.Any(), gomock.Any()).Return(nil, fieldNotFound())
	resp, _ := fieldDataRun(t, mock, "Custom.Missing", "")
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Field not found", resp.Diagnostics.Errors()[0].Summary())
}

func TestFieldDataSource_OtherErrorIsReturned(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
	mock.EXPECT().GetWorkItemField(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := fieldDataRun(t, mock, "System.Title", "")
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error reading field", resp.Diagnostics.Errors()[0].Summary())
}

func fieldDeleteRun(t *testing.T, r *FieldResource) *resource.DeleteResponse {
	t.Helper()
	oldTimeout := fieldDeleteTimeout
	fieldDeleteTimeout = 5 * time.Second
	t.Cleanup(func() { fieldDeleteTimeout = oldTimeout })

	s := fieldTestSchema(t)
	state := tfsdk.State{Schema: s, Raw: fieldRaw(t, fieldStateModel(false, false))}
	resp := &resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	return resp
}

func fieldBadRequest(message string) error {
	return azuredevops.WrappedError{StatusCode: converter.Int(400), Message: converter.String(message)}
}

func TestFieldDelete_AlreadyGoneIsSuccess(t *testing.T) {
	r, mock := fieldTestResource(t)
	mock.EXPECT().DeleteWorkItemField(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.DeleteWorkItemFieldArgs) error {
			assert.Equal(t, fieldTestRef, *args.FieldNameOrRefName)
			assert.Nil(t, args.Project)
			return fieldNotFound()
		},
	)
	assert.False(t, fieldDeleteRun(t, r).Diagnostics.HasError())
}

func TestFieldDelete_RetriesWhileAWorkItemTypeStillReferencesTheField(t *testing.T) {
	r, mock := fieldTestResource(t)
	gomock.InOrder(
		mock.EXPECT().DeleteWorkItemField(gomock.Any(), gomock.Any()).Return(fieldBadRequest("VS402806: Work item type 'x' does not contain field")),
		mock.EXPECT().DeleteWorkItemField(gomock.Any(), gomock.Any()).Return(nil),
	)
	assert.False(t, fieldDeleteRun(t, r).Diagnostics.HasError())
}

func TestFieldDelete_StaleWorkItemTypeReferenceIsRetriedNotTreatedAsGone(t *testing.T) {
	r, mock := fieldTestResource(t)
	stale := azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("VS402805: Cannot find work item type in process")}
	gomock.InOrder(
		mock.EXPECT().DeleteWorkItemField(gomock.Any(), gomock.Any()).Return(stale),
		mock.EXPECT().DeleteWorkItemField(gomock.Any(), gomock.Any()).Return(nil),
	)
	assert.False(t, fieldDeleteRun(t, r).Diagnostics.HasError())
}

func TestFieldDelete_OtherErrorIsReturnedNotTreatedAsGone(t *testing.T) {
	r, mock := fieldTestResource(t)
	mock.EXPECT().DeleteWorkItemField(gomock.Any(), gomock.Any()).Return(fieldBadRequest("VS403: something else"))
	resp := fieldDeleteRun(t, r)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error deleting field", resp.Diagnostics.Errors()[0].Summary())
}

func TestFieldDeleteRetryable(t *testing.T) {
	assert.True(t, fieldDeleteRetryable(fieldBadRequest("VS402806: Work item type does not contain field")))
	assert.True(t, fieldDeleteRetryable(fieldBadRequest("VS402805: Cannot find work item type")))
	assert.False(t, fieldDeleteRetryable(fieldBadRequest("VS800075: project does not exist")))
	assert.False(t, fieldDeleteRetryable(errors.New("boom")))
}
