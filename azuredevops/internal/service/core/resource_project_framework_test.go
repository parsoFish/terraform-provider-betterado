//go:build all || core

package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/operations"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	testProjectID  = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	testTeamID     = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	testProcessID  = uuid.MustParse("33333333-3333-3333-3333-333333333333")
	testOperation  = uuid.MustParse("44444444-4444-4444-4444-444444444444")
	testImageURL   = "https://example.invalid/_apis/GraphProfile/MemberAvatars/22222222?size=2"
	testUpdateTime = time.Date(2026, 12, 4, 5, 57, 33, 247000000, time.UTC)
)

func projectSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewProjectResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() diagnostics: %v", resp.Diagnostics)
	return resp.Schema
}

func fastProjectPolling(t *testing.T) {
	t.Helper()
	delay, interval := projectOperationPollDelay, projectOperationPollInterval
	projectOperationPollDelay, projectOperationPollInterval = time.Millisecond, time.Millisecond
	t.Cleanup(func() { projectOperationPollDelay, projectOperationPollInterval = delay, interval })
}

type projectMocks struct {
	core *azdosdkmocks.MockCoreClient
	ops  *azdosdkmocks.MockOperationsClient
}

func newProjectResource(t *testing.T) (*ProjectResource, projectMocks) {
	t.Helper()
	fastProjectPolling(t)
	ctrl := gomock.NewController(t)
	mocks := projectMocks{core: azdosdkmocks.NewMockCoreClient(ctrl), ops: azdosdkmocks.NewMockOperationsClient(ctrl)}
	agg := &client.AggregatedClient{CoreClient: mocks.core, OperationsClient: mocks.ops, Ctx: context.Background()}
	return &ProjectResource{client: agg}, mocks
}

func nullProjectModel() projectModel {
	return projectModel{
		ID: types.StringNull(), Name: types.StringNull(), Description: types.StringNull(),
		Visibility: types.StringNull(), VersionControl: types.StringNull(),
		WorkItemTemplate: types.StringNull(), ProcessTemplateID: types.StringNull(),
		Abbreviation: types.StringNull(), State: types.StringNull(), Revision: types.Int64Null(),
		LastUpdateTime: types.StringNull(), DefaultTeamID: types.StringNull(),
		DefaultTeamName: types.StringNull(), WebURL: types.StringNull(),
		DefaultTeamImageURL: types.StringNull(), Timeouts: types.ObjectNull(projectTimeoutsAttrTypes()),
	}
}

// unknownProjectModel is a plan for a create: what the config leaves open is unknown.
func unknownProjectModel(name string) projectModel {
	m := nullProjectModel()
	m.ID = types.StringUnknown()
	m.Name = types.StringValue(name)
	m.Description = types.StringValue("")
	m.Visibility = types.StringValue("private")
	m.VersionControl = types.StringUnknown()
	m.WorkItemTemplate = types.StringUnknown()
	m.ProcessTemplateID = types.StringUnknown()
	m.Abbreviation = types.StringUnknown()
	m.State = types.StringUnknown()
	m.Revision = types.Int64Unknown()
	m.LastUpdateTime = types.StringUnknown()
	m.DefaultTeamID = types.StringUnknown()
	m.DefaultTeamName = types.StringUnknown()
	m.WebURL = types.StringUnknown()
	m.DefaultTeamImageURL = types.StringUnknown()
	return m
}

func rawOfProject(t *testing.T, m projectModel) tftypes.Value {
	t.Helper()
	s := projectSchema(t)
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func nullProjectRaw(t *testing.T) tftypes.Value {
	s := projectSchema(t)
	return tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
}

func apiProject(name string) *core.TeamProject {
	vis := core.ProjectVisibilityValues.Private
	state := core.ProjectStateValues.WellFormed
	return &core.TeamProject{
		Id: &testProjectID, Name: converter.String(name), Visibility: &vis, State: &state,
		Revision:       converter.UInt64(7),
		LastUpdateTime: &azuredevops.Time{Time: testUpdateTime},
		DefaultTeam:    &core.WebApiTeamRef{Id: &testTeamID, Name: converter.String(name + " Team")},
		Links:          map[string]interface{}{"web": map[string]interface{}{"href": "https://example.invalid/" + name}},
		Capabilities: &map[string]map[string]string{
			"versioncontrol":  {"sourceControlType": "Git"},
			"processTemplate": {"templateTypeId": testProcessID.String()},
		},
	}
}

// expectReads wires the lookups every flatten makes: the process template name and the
// default team image URL from the project list.
func (m projectMocks) expectReads() {
	agile := "Agile"
	m.core.EXPECT().GetProcessById(gomock.Any(), gomock.Any()).
		Return(&core.Process{Name: &agile}, nil).AnyTimes()
	m.core.EXPECT().GetProjects(gomock.Any(), gomock.Any()).
		Return(&core.GetProjectsResponseValue{Value: []core.TeamProjectReference{
			{Id: &testProjectID, DefaultTeamImageUrl: &testImageURL},
		}}, nil).AnyTimes()
}

func succeededOperation() *operations.Operation {
	status := operations.OperationStatusValues.Succeeded
	return &operations.Operation{Id: &testOperation, Status: &status}
}

func notFoundErr() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
}

// ── schema ────────────────────────────────────────────────────────────────────

func TestProjectResource_Schema_ReadOnlyAttributes(t *testing.T) {
	s := projectSchema(t)
	for _, name := range []string{
		"state", "revision", "last_update_time", "default_team_id",
		"default_team_name", "web_url", "default_team_image_url",
	} {
		a, ok := s.Attributes[name]
		require.True(t, ok, "attribute %q must exist", name)
		assert.True(t, a.IsComputed(), "%q must be Computed", name)
		assert.False(t, a.IsOptional(), "%q must not be configurable", name)
		assert.False(t, a.IsRequired(), "%q must not be required", name)
	}
}

func TestProjectResource_Schema_Abbreviation(t *testing.T) {
	a, ok := projectSchema(t).Attributes["abbreviation"]
	require.True(t, ok)
	assert.True(t, a.IsOptional())
	assert.True(t, a.IsComputed())
}

func TestProjectResource_Schema_DefaultsAndTimeoutsBlock(t *testing.T) {
	s := projectSchema(t)
	for name, want := range map[string]string{"description": "", "visibility": "private"} {
		a, ok := s.Attributes[name].(schema.StringAttribute)
		require.True(t, ok, name)
		require.NotNil(t, a.Default, "%s must default so removing it from the configuration resets it", name)
		var resp defaults.StringResponse
		a.Default.DefaultString(context.Background(), defaults.StringRequest{}, &resp)
		assert.Equal(t, want, resp.PlanValue.ValueString(), name)
	}
	_, ok := s.Blocks["timeouts"]
	assert.True(t, ok, "the timeouts block must exist")
}

// ── timeouts ──────────────────────────────────────────────────────────────────

func timeoutsObject(t *testing.T, values map[string]string) types.Object {
	t.Helper()
	attrs := make(map[string]attr.Value, len(projectTimeoutNames))
	for _, name := range projectTimeoutNames {
		if v, ok := values[name]; ok {
			attrs[name] = types.StringValue(v)
		} else {
			attrs[name] = types.StringNull()
		}
	}
	obj, diags := types.ObjectValue(projectTimeoutsAttrTypes(), attrs)
	require.False(t, diags.HasError(), "%v", diags)
	return obj
}

func TestProjectTimeout(t *testing.T) {
	t.Run("an absent block gives the default", func(t *testing.T) {
		got, diags := projectTimeout(types.ObjectNull(projectTimeoutsAttrTypes()), projectTimeoutCreate, 7*time.Minute)
		assert.False(t, diags.HasError())
		assert.Equal(t, 7*time.Minute, got)
	})
	t.Run("an unset operation gives the default", func(t *testing.T) {
		got, _ := projectTimeout(timeoutsObject(t, map[string]string{"delete": "1m"}), projectTimeoutCreate, 7*time.Minute)
		assert.Equal(t, 7*time.Minute, got)
	})
	t.Run("a set operation wins", func(t *testing.T) {
		got, diags := projectTimeout(timeoutsObject(t, map[string]string{"create": "90m"}), projectTimeoutCreate, 7*time.Minute)
		assert.False(t, diags.HasError())
		assert.Equal(t, 90*time.Minute, got)
	})
	t.Run("a malformed or non-positive value is an error", func(t *testing.T) {
		for _, bad := range []string{"soon", "", "0s", "-5m"} {
			_, diags := projectTimeout(timeoutsObject(t, map[string]string{"update": bad}), projectTimeoutUpdate, time.Minute)
			assert.True(t, diags.HasError(), "%q", bad)
		}
	})
}

func TestProjectDefaultTimeouts(t *testing.T) {
	assert.Equal(t, time.Hour, defaultProjectCreateTimeout)
	assert.Equal(t, 5*time.Minute, defaultProjectReadTimeout)
	assert.Equal(t, time.Hour, defaultProjectUpdateTimeout)
	assert.Equal(t, time.Hour, defaultProjectDeleteTimeout)
}

// ── CRUD ──────────────────────────────────────────────────────────────────────

// Create must put the project id in the state: without it the apply fails with
// "unknown value for id" and the project is left behind.
func TestProjectResource_Create_SetsIDAndReadOnlyAttributes(t *testing.T) {
	r, m := newProjectResource(t)
	s := projectSchema(t)
	m.expectReads()

	agile := "Agile"
	m.core.EXPECT().GetProcesses(gomock.Any(), gomock.Any()).
		Return(&[]core.Process{{Id: &testProcessID, Name: &agile}}, nil)
	var sent *core.TeamProject
	m.core.EXPECT().QueueCreateProject(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args core.QueueCreateProjectArgs) (*operations.OperationReference, error) {
			sent = args.ProjectToCreate
			return &operations.OperationReference{Id: &testOperation}, nil
		})
	m.ops.EXPECT().GetOperation(gomock.Any(), gomock.Any()).Return(succeededOperation(), nil)
	m.core.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(apiProject("demo"), nil)

	plan := unknownProjectModel("demo")
	plan.Abbreviation = types.StringValue("DMO")
	req := resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: rawOfProject(t, plan)}}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: nullProjectRaw(t)}}
	r.Create(context.Background(), req, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	require.NotNil(t, sent.Abbreviation, "the configured abbreviation must be sent")
	assert.Equal(t, "DMO", *sent.Abbreviation)
	assert.Equal(t, core.ProjectVisibilityValues.Private, *sent.Visibility)

	var got projectModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, testProjectID.String(), got.ID.ValueString())
	assert.Equal(t, "", got.Description.ValueString(), "an omitted description reads back as empty, never unknown")
	assert.Equal(t, "private", got.Visibility.ValueString())
	assert.Equal(t, "wellFormed", got.State.ValueString())
	assert.Equal(t, int64(7), got.Revision.ValueInt64())
	assert.Equal(t, "2026-12-04T05:57:33.247Z", got.LastUpdateTime.ValueString())
	assert.Equal(t, testTeamID.String(), got.DefaultTeamID.ValueString())
	assert.Equal(t, "demo Team", got.DefaultTeamName.ValueString())
	assert.Equal(t, "https://example.invalid/demo", got.WebURL.ValueString())
	assert.Equal(t, testImageURL, got.DefaultTeamImageURL.ValueString())
	assert.Equal(t, "Agile", got.WorkItemTemplate.ValueString())
	assert.Equal(t, "Git", got.VersionControl.ValueString())
	assert.False(t, got.Abbreviation.IsUnknown())
}

func TestProjectResource_Create_FailedOperationIsAnError(t *testing.T) {
	r, m := newProjectResource(t)
	s := projectSchema(t)

	agile := "Agile"
	m.core.EXPECT().GetProcesses(gomock.Any(), gomock.Any()).
		Return(&[]core.Process{{Id: &testProcessID, Name: &agile}}, nil)
	m.core.EXPECT().QueueCreateProject(gomock.Any(), gomock.Any()).
		Return(&operations.OperationReference{Id: &testOperation}, nil)
	failed := operations.OperationStatusValues.Failed
	m.ops.EXPECT().GetOperation(gomock.Any(), gomock.Any()).
		Return(&operations.Operation{Status: &failed, DetailedMessage: converter.String("quota exceeded")}, nil)

	req := resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: rawOfProject(t, unknownProjectModel("demo"))}}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: nullProjectRaw(t)}}
	r.Create(context.Background(), req, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "quota exceeded")
}

func TestProjectResource_Read(t *testing.T) {
	t.Run("a 404 removes the resource", func(t *testing.T) {
		r, m := newProjectResource(t)
		s := projectSchema(t)
		m.core.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())

		state := nullProjectModel()
		state.ID = types.StringValue(testProjectID.String())
		resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: rawOfProject(t, state)}}
		r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: rawOfProject(t, state)}}, resp)

		assert.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull(), "the resource must be removed from the state")
	})

	t.Run("another error is returned, not treated as gone", func(t *testing.T) {
		r, m := newProjectResource(t)
		s := projectSchema(t)
		m.core.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

		state := nullProjectModel()
		state.ID = types.StringValue(testProjectID.String())
		resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: rawOfProject(t, state)}}
		r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: rawOfProject(t, state)}}, resp)

		assert.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})

	t.Run("a description cleared outside Terraform is detected", func(t *testing.T) {
		r, m := newProjectResource(t)
		s := projectSchema(t)
		m.expectReads()
		m.core.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(apiProject("demo"), nil) // no description

		state := nullProjectModel()
		state.ID = types.StringValue(testProjectID.String())
		state.Description = types.StringValue("was set")
		resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: rawOfProject(t, state)}}
		r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: rawOfProject(t, state)}}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		var got projectModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "", got.Description.ValueString())
	})
}

func TestProjectResource_Update_SendsAbbreviationAndClearsDescription(t *testing.T) {
	r, m := newProjectResource(t)
	s := projectSchema(t)
	m.expectReads()

	var sent *core.TeamProject
	m.core.EXPECT().UpdateProject(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args core.UpdateProjectArgs) (*operations.OperationReference, error) {
			sent = args.ProjectUpdate
			return &operations.OperationReference{Id: &testOperation}, nil
		})
	m.ops.EXPECT().GetOperation(gomock.Any(), gomock.Any()).Return(succeededOperation(), nil)
	updated := apiProject("demo")
	updated.Abbreviation = converter.String("DMO")
	m.core.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(updated, nil)

	state := nullProjectModel()
	state.ID = types.StringValue(testProjectID.String())
	state.Name = types.StringValue("demo")
	state.Description = types.StringValue("was set")
	state.Visibility = types.StringValue("private")
	state.Abbreviation = types.StringValue("")
	plan := state
	plan.Description = types.StringValue("")
	plan.Abbreviation = types.StringValue("DMO")

	req := resource.UpdateRequest{
		State: tfsdk.State{Schema: s, Raw: rawOfProject(t, state)},
		Plan:  tfsdk.Plan{Schema: s, Raw: rawOfProject(t, plan)},
	}
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: rawOfProject(t, state)}}
	r.Update(context.Background(), req, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	require.NotNil(t, sent.Abbreviation)
	assert.Equal(t, "DMO", *sent.Abbreviation)
	require.NotNil(t, sent.Description, "clearing the description must be sent as an empty string")
	assert.Equal(t, "", *sent.Description)
	assert.Nil(t, sent.Name, "an unchanged name is not sent")

	var got projectModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "DMO", got.Abbreviation.ValueString())
}
