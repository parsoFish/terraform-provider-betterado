//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var witTemplateTestID = uuid.MustParse(witMiscTestObjectID)

func witTemplateTestResource(t *testing.T) (*WorkItemTemplateResource, *azdosdkmocks.MockWorkitemtrackingClient) {
	t.Helper()
	c, mock := witMiscTestClient(t)
	return &WorkItemTemplateResource{client: c}, mock
}

func witTemplateTestMap(kv map[string]string) types.Map {
	values := map[string]attr.Value{}
	for k, v := range kv {
		values[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, values)
}

func witTemplateTestPlan(name, description string, fields types.Map) workItemTemplateModel {
	return workItemTemplateModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue(witMiscTestProjectID), TeamID: types.StringValue(witMiscTestTeamID),
		Name: types.StringValue(name), Description: types.StringValue(description), WorkItemTypeName: types.StringValue("Task"),
		Fields: fields,
	}
}

func witTemplateTestState(name string, fields types.Map) workItemTemplateModel {
	m := witTemplateTestPlan(name, "", fields)
	m.ID = types.StringValue(witTemplateTestID.String())
	return m
}

func witTemplateTestAPI(name, description string, fields map[string]string) *workitemtracking.WorkItemTemplate {
	t := &workitemtracking.WorkItemTemplate{
		Id: &witTemplateTestID, Name: converter.String(name), WorkItemTypeName: converter.String("Task"),
	}
	if description != "" {
		t.Description = converter.String(description)
	}
	if fields != nil {
		t.Fields = &fields
	}
	return t
}

func witTemplateTestStateOf(t *testing.T, st tfsdk.State) workItemTemplateModel {
	t.Helper()
	var m workItemTemplateModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

func TestWorkItemTemplate_Schema(t *testing.T) {
	s := witMiscTestResourceSchema(t, NewWorkItemTemplateResource())
	for _, name := range []string{"project_id", "team_id", "name", "work_item_type_name"} {
		assert.True(t, s.Attributes[name].IsRequired(), name)
	}
	assert.True(t, s.Attributes["id"].IsComputed())
	assert.True(t, s.Attributes["fields"].IsOptional())
	assert.True(t, s.Attributes["description"].IsOptional())

	validate := func(attr, value string) bool {
		a := s.Attributes[attr].(schema.StringAttribute)
		resp := &validator.StringResponse{}
		for _, v := range a.Validators {
			v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(attr), ConfigValue: types.StringValue(value)}, resp)
		}
		return resp.Diagnostics.HasError()
	}
	assert.False(t, validate("team_id", witMiscTestTeamID))
	assert.True(t, validate("team_id", "My Team"))
	assert.True(t, validate("project_id", "x"))
	assert.True(t, validate("name", " "))
	assert.True(t, validate("work_item_type_name", ""))
}

func TestWorkItemTemplate_Create_StateFromWriteResponse(t *testing.T) {
	r, mock := witTemplateTestResource(t)
	mock.EXPECT().CreateTemplate(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.CreateTemplateArgs) (*workitemtracking.WorkItemTemplate, error) {
			assert.Equal(t, witMiscTestProjectID, *args.Project)
			assert.Equal(t, witMiscTestTeamID, *args.Team)
			assert.Equal(t, "Bug triage", *args.Template.Name)
			assert.Equal(t, "Task", *args.Template.WorkItemTypeName)
			assert.Equal(t, "triage", *args.Template.Description)
			assert.Equal(t, map[string]string{"System.Title": "Triage", "System.Tags": "triage"}, *args.Template.Fields)
			return witTemplateTestAPI("Bug triage", "triage", map[string]string{"System.Title": "Triage", "System.Tags": "triage"}), nil
		},
	)
	// No GetTemplate is expected: the POST answer is the state.

	plan := witTemplateTestPlan("Bug triage", "triage", witTemplateTestMap(map[string]string{"System.Title": "Triage", "System.Tags": "triage"}))
	resp := witMiscTestResourceCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := witTemplateTestStateOf(t, resp.State)
	assert.Equal(t, witTemplateTestID.String(), got.ID.ValueString())
	assert.Equal(t, "Bug triage", got.Name.ValueString())
	assert.Equal(t, "triage", got.Description.ValueString())
	assert.Equal(t, "Task", got.WorkItemTypeName.ValueString())
	assert.Equal(t, 2, len(got.Fields.Elements()))
}

// A template without fields: the unset attribute stays null, an explicit {} stays {}.
func TestWorkItemTemplate_Create_NoFieldsKeepsConfiguredShape(t *testing.T) {
	for name, tc := range map[string]struct {
		plan types.Map
		null bool
	}{
		"unset":    {types.MapNull(types.StringType), true},
		"explicit": {witTemplateTestMap(nil), false},
	} {
		t.Run(name, func(t *testing.T) {
			r, mock := witTemplateTestResource(t)
			mock.EXPECT().CreateTemplate(gomock.Any(), gomock.Any()).Return(witTemplateTestAPI("t", "", nil), nil)
			resp := witMiscTestResourceCreate(t, r, witTemplateTestPlan("t", "", tc.plan))
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			got := witTemplateTestStateOf(t, resp.State)
			assert.Equal(t, tc.null, got.Fields.IsNull())
			assert.Equal(t, "", got.Description.ValueString())
		})
	}
}

func TestWorkItemTemplate_Create_ErrorAndEmptyAnswer(t *testing.T) {
	r, mock := witTemplateTestResource(t)
	mock.EXPECT().CreateTemplate(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := witMiscTestResourceCreate(t, r, witTemplateTestPlan("t", "", types.MapNull(types.StringType)))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")

	mock.EXPECT().CreateTemplate(gomock.Any(), gomock.Any()).Return(&workitemtracking.WorkItemTemplate{}, nil)
	resp = witMiscTestResourceCreate(t, r, witTemplateTestPlan("t", "", types.MapNull(types.StringType)))
	assert.True(t, resp.Diagnostics.HasError(), "an answer without an id is an error")
}

func TestWorkItemTemplate_Read(t *testing.T) {
	r, mock := witTemplateTestResource(t)
	mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetTemplateArgs) (*workitemtracking.WorkItemTemplate, error) {
			assert.Equal(t, witMiscTestTeamID, *args.Team)
			assert.Equal(t, witTemplateTestID, *args.TemplateId)
			return witTemplateTestAPI("renamed", "d", map[string]string{"System.Title": "x"}), nil
		},
	)
	resp := witMiscTestResourceRead(t, r, witTemplateTestState("old", types.MapNull(types.StringType)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := witTemplateTestStateOf(t, resp.State)
	assert.Equal(t, "renamed", got.Name.ValueString())
	assert.Equal(t, "x", got.Fields.Elements()["System.Title"].(types.String).ValueString())
}

func TestWorkItemTemplate_Read_NotFoundRemovesResource(t *testing.T) {
	r, mock := witTemplateTestResource(t)
	mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(nil, witMiscTestNotFound())
	resp := witMiscTestResourceRead(t, r, witTemplateTestState("t", types.MapNull(types.StringType)))
	assert.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

// The service answers 400 (not 404) for a template that does not exist.
func witTemplateTestGone() error {
	return azuredevops.WrappedError{
		StatusCode: converter.Int(400),
		TypeKey:    converter.String("WorkItemTemplateNotFoundException"),
		Message:    converter.String("Work item template with id could not be found."),
	}
}

func TestWorkItemTemplate_GoneIsDetectedByTypeKey(t *testing.T) {
	r, mock := witTemplateTestResource(t)
	mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(nil, witTemplateTestGone())
	mock.EXPECT().DeleteTemplate(gomock.Any(), gomock.Any()).Return(witTemplateTestGone())

	state := witTemplateTestState("t", types.MapNull(types.StringType))
	read := witMiscTestResourceRead(t, r, state)
	assert.False(t, read.Diagnostics.HasError())
	assert.True(t, read.State.Raw.IsNull(), "a template deleted outside Terraform leaves the state")
	assert.False(t, witMiscTestResourceDelete(t, r, state).Diagnostics.HasError())

	assert.True(t, witTemplateGone(witMiscTestNotFound()))
	assert.False(t, witTemplateGone(witMiscTestServerError()), "any other failure is a real error")
	assert.False(t, witTemplateGone(azuredevops.WrappedError{StatusCode: converter.Int(400), TypeKey: converter.String("OtherException")}))
}

func TestWorkItemTemplate_Read_OtherErrorIsNotTreatedAsGone(t *testing.T) {
	r, mock := witTemplateTestResource(t)
	mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(nil, witMiscTestServerError())
	resp := witMiscTestResourceRead(t, r, witTemplateTestState("t", types.MapNull(types.StringType)))
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

// A rename is a PUT whose answer is the state, whatever a read straight after would say.
func TestWorkItemTemplate_Update_StateFromWriteResponse(t *testing.T) {
	r, mock := witTemplateTestResource(t)
	mock.EXPECT().ReplaceTemplate(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.ReplaceTemplateArgs) (*workitemtracking.WorkItemTemplate, error) {
			assert.Equal(t, witTemplateTestID, *args.TemplateId)
			assert.Equal(t, "new", *args.TemplateContent.Name)
			assert.Equal(t, map[string]string{"System.Title": "New"}, *args.TemplateContent.Fields)
			return witTemplateTestAPI("new", "", map[string]string{"System.Title": "New"}), nil
		},
	)
	plan := witTemplateTestPlan("new", "", witTemplateTestMap(map[string]string{"System.Title": "New"}))
	plan.ID = types.StringValue(witTemplateTestID.String())
	resp := witMiscTestResourceUpdate(t, r, witTemplateTestState("old", witTemplateTestMap(map[string]string{"System.Title": "Old"})), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := witTemplateTestStateOf(t, resp.State)
	assert.Equal(t, "new", got.Name.ValueString())
	assert.Equal(t, "New", got.Fields.Elements()["System.Title"].(types.String).ValueString())
}

func TestWorkItemTemplate_Update_ErrorIsReturned(t *testing.T) {
	r, mock := witTemplateTestResource(t)
	mock.EXPECT().ReplaceTemplate(gomock.Any(), gomock.Any()).Return(nil, errors.New("rejected"))
	plan := witTemplateTestPlan("new", "", types.MapNull(types.StringType))
	plan.ID = types.StringValue(witTemplateTestID.String())
	resp := witMiscTestResourceUpdate(t, r, witTemplateTestState("old", types.MapNull(types.StringType)), plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "rejected")
}

func TestWorkItemTemplate_Delete(t *testing.T) {
	r, mock := witTemplateTestResource(t)
	mock.EXPECT().DeleteTemplate(gomock.Any(), gomock.Any()).Return(nil)
	assert.False(t, witMiscTestResourceDelete(t, r, witTemplateTestState("t", types.MapNull(types.StringType))).Diagnostics.HasError())

	mock.EXPECT().DeleteTemplate(gomock.Any(), gomock.Any()).Return(witMiscTestNotFound())
	assert.False(t, witMiscTestResourceDelete(t, r, witTemplateTestState("t", types.MapNull(types.StringType))).Diagnostics.HasError(), "already gone")

	mock.EXPECT().DeleteTemplate(gomock.Any(), gomock.Any()).Return(witMiscTestServerError())
	assert.True(t, witMiscTestResourceDelete(t, r, witTemplateTestState("t", types.MapNull(types.StringType))).Diagnostics.HasError())
}

func witTemplateTestImport(t *testing.T, id string) resource.ImportStateResponse {
	t.Helper()
	r := &WorkItemTemplateResource{}
	sch := witMiscTestSchemaResponse(t, r)
	resp := resource.ImportStateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
	return resp
}

func TestWorkItemTemplate_Import(t *testing.T) {
	resp := witTemplateTestImport(t, witMiscTestProjectID+"/"+witMiscTestTeamID+"/"+witMiscTestObjectID)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := witTemplateTestStateOf(t, resp.State)
	assert.Equal(t, witMiscTestProjectID, got.ProjectID.ValueString())
	assert.Equal(t, witMiscTestTeamID, got.TeamID.ValueString())
	assert.Equal(t, witMiscTestObjectID, got.ID.ValueString())

	for _, bad := range []string{"", "a", "a/b", "a/b/", "//c", witMiscTestProjectID + "/team name/" + witMiscTestObjectID, witMiscTestProjectID + "/" + witMiscTestTeamID + "/not-a-uuid"} {
		assert.True(t, witTemplateTestImport(t, bad).Diagnostics.HasError(), "id %q", bad)
	}
}
