//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	teamFieldValuesTestProjectID = "6ddb680c-093d-4953-9561-2266eb7af800"
	teamFieldValuesTestTeamID    = "11111111-2222-3333-4444-555555555555"
	teamFieldValuesTestRoot      = `Fabrikam`
	teamFieldValuesTestWeb       = `Fabrikam\Web`
)

var teamFieldValuesTestFastSettle = teamFieldValuesSettleConfig{timeout: 2 * time.Second, interval: time.Millisecond, stableReads: 2}

func teamFieldValuesTestNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
}

func teamFieldValuesTestWire(defaultValue string, values ...adowork.TeamFieldValue) *adowork.TeamFieldValues {
	return &adowork.TeamFieldValues{
		DefaultValue: converter.String(defaultValue),
		Field:        &adowork.FieldReference{ReferenceName: converter.String("System.AreaPath")},
		Values:       &values,
	}
}

func teamFieldValuesTestValue(value string, includeChildren bool) adowork.TeamFieldValue {
	return adowork.TeamFieldValue{Value: converter.String(value), IncludeChildren: converter.Bool(includeChildren)}
}

// teamFieldValuesTestServed is what the service serves for a team owning the root
// and the web area, the web area with its children.
func teamFieldValuesTestServed() *adowork.TeamFieldValues {
	return teamFieldValuesTestWire(teamFieldValuesTestWeb,
		teamFieldValuesTestValue(teamFieldValuesTestRoot, false),
		teamFieldValuesTestValue(teamFieldValuesTestWeb, true))
}

func teamFieldValuesTestPlanModel(t *testing.T) teamFieldValuesResourceModel {
	t.Helper()
	element := func(value string, includeChildren bool) teamFieldValuesElementModel {
		return teamFieldValuesElementModel{Value: types.StringValue(value), IncludeChildren: types.BoolValue(includeChildren)}
	}
	set, diags := types.SetValueFrom(context.Background(), teamFieldValuesElementType,
		[]teamFieldValuesElementModel{element(teamFieldValuesTestWeb, true), element(teamFieldValuesTestRoot, false)})
	require.False(t, diags.HasError(), "%v", diags)
	return teamFieldValuesResourceModel{
		ID:                 types.StringUnknown(),
		ProjectID:          types.StringValue(teamFieldValuesTestProjectID),
		TeamID:             types.StringValue(teamFieldValuesTestTeamID),
		DefaultValue:       types.StringValue(teamFieldValuesTestWeb),
		Values:             set,
		FieldReferenceName: types.StringUnknown(),
	}
}

func teamFieldValuesTestPatch() *adowork.TeamFieldValuesPatch {
	values := []adowork.TeamFieldValue{
		teamFieldValuesTestValue(teamFieldValuesTestRoot, false),
		teamFieldValuesTestValue(teamFieldValuesTestWeb, true),
	}
	return &adowork.TeamFieldValuesPatch{DefaultValue: converter.String(teamFieldValuesTestWeb), Values: &values}
}

func teamFieldValuesTestResource(mock *azdosdkmocks.MockWorkClient) *TeamFieldValuesResource {
	return &TeamFieldValuesResource{
		client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()},
		settle: teamFieldValuesTestFastSettle,
	}
}

func teamFieldValuesTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewTeamFieldValuesResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func teamFieldValuesTestArgs() adowork.GetTeamFieldValuesArgs {
	return adowork.GetTeamFieldValuesArgs{
		Project: converter.String(teamFieldValuesTestProjectID),
		Team:    converter.String(teamFieldValuesTestTeamID),
	}
}

func teamFieldValuesTestUpdateArgs(patch *adowork.TeamFieldValuesPatch) adowork.UpdateTeamFieldValuesArgs {
	return adowork.UpdateTeamFieldValuesArgs{
		Project: converter.String(teamFieldValuesTestProjectID),
		Team:    converter.String(teamFieldValuesTestTeamID),
		Patch:   patch,
	}
}

func teamFieldValuesTestPlan(t *testing.T, model teamFieldValuesResourceModel) tfsdk.Plan {
	t.Helper()
	s := teamFieldValuesTestSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &model).HasError())
	return plan
}

func teamFieldValuesTestState(t *testing.T) tfsdk.State {
	t.Helper()
	s := teamFieldValuesTestSchema(t).Schema
	model, diags := teamFieldValuesFlattenResource(teamFieldValuesTestProjectID, teamFieldValuesTestTeamID, teamFieldValuesTestServed())
	require.False(t, diags.HasError(), "%v", diags)
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state
}

func teamFieldValuesTestCreate(t *testing.T, r *TeamFieldValuesResource) *resource.CreateResponse {
	t.Helper()
	s := teamFieldValuesTestSchema(t).Schema
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: teamFieldValuesTestPlan(t, teamFieldValuesTestPlanModel(t))}, resp)
	return resp
}

func TestTeamFieldValuesResource_Schema(t *testing.T) {
	s := teamFieldValuesTestSchema(t).Schema
	for _, name := range []string{"project_id", "team_id", "default_value", "values"} {
		require.Contains(t, s.Attributes, name)
		assert.True(t, s.Attributes[name].IsRequired(), name)
	}
	for _, name := range []string{"id", "field_reference_name"} {
		require.Contains(t, s.Attributes, name)
		assert.True(t, s.Attributes[name].IsComputed(), name)
		assert.False(t, s.Attributes[name].IsOptional(), name)
	}
}

func TestTeamFieldValuesResource_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), teamFieldValuesTestUpdateArgs(teamFieldValuesTestPatch())).Return(teamFieldValuesTestServed(), nil)
	mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(teamFieldValuesTestServed(), nil).Times(2)

	resp := teamFieldValuesTestCreate(t, teamFieldValuesTestResource(mock))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got teamFieldValuesResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, teamFieldValuesTestProjectID+"/"+teamFieldValuesTestTeamID, got.ID.ValueString())
	assert.Equal(t, teamFieldValuesTestWeb, got.DefaultValue.ValueString())
	assert.Equal(t, "System.AreaPath", got.FieldReferenceName.ValueString())
	elements, diags := teamFieldValuesElements(context.Background(), got.Values)
	require.False(t, diags.HasError())
	assert.ElementsMatch(t, []teamFieldValuesElementModel{
		{Value: types.StringValue(teamFieldValuesTestRoot), IncludeChildren: types.BoolValue(false)},
		{Value: types.StringValue(teamFieldValuesTestWeb), IncludeChildren: types.BoolValue(true)},
	}, elements)
}

// The service can keep answering with the previous area paths for a moment after it
// accepted the write: Create waits until the reads show it, so the refresh that
// follows the apply does not see a change, and it builds the state from the settled
// read when the write's own response does not carry what was written.
func TestTeamFieldValuesResource_Create_WaitsForAStaleRead(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	stale := teamFieldValuesTestWire("")
	mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), gomock.Any()).Return(stale, nil)
	gomock.InOrder(
		mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(stale, nil),
		mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(nil, teamFieldValuesTestNotFound()),
		mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(teamFieldValuesTestServed(), nil).Times(2),
	)

	resp := teamFieldValuesTestCreate(t, teamFieldValuesTestResource(mock))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got teamFieldValuesResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, teamFieldValuesTestWeb, got.DefaultValue.ValueString())
	assert.Len(t, got.Values.Elements(), 2)
}

func TestTeamFieldValuesResource_Create_FailsWhenTheServiceNeverShowsTheWrite(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), gomock.Any()).Return(teamFieldValuesTestServed(), nil)
	mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(teamFieldValuesTestWire(""), nil).AnyTimes()

	r := teamFieldValuesTestResource(mock)
	r.settle = teamFieldValuesSettleConfig{timeout: 20 * time.Millisecond, interval: time.Millisecond, stableReads: 2}
	resp := teamFieldValuesTestCreate(t, r)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the write")
}

func TestTeamFieldValuesResource_Create_ReportsTheServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := teamFieldValuesTestCreate(t, teamFieldValuesTestResource(mock))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestTeamFieldValuesResource_Create_ReportsAReadErrorWhileSettling(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), gomock.Any()).Return(teamFieldValuesTestServed(), nil)
	mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(nil, errors.New("denied"))

	resp := teamFieldValuesTestCreate(t, teamFieldValuesTestResource(mock))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

func TestTeamFieldValuesResource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	// The service now serves one area path fewer than the state holds.
	mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(
		teamFieldValuesTestWire(teamFieldValuesTestRoot, teamFieldValuesTestValue(teamFieldValuesTestRoot, true)), nil,
	)

	resp := &resource.ReadResponse{State: teamFieldValuesTestState(t)}
	teamFieldValuesTestResource(mock).Read(context.Background(), resource.ReadRequest{State: teamFieldValuesTestState(t)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got teamFieldValuesResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, teamFieldValuesTestRoot, got.DefaultValue.ValueString())
	assert.Len(t, got.Values.Elements(), 1)
}

func TestTeamFieldValuesResource_Read_NoAreaPathsLeavesNullDefault(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(&adowork.TeamFieldValues{Values: &[]adowork.TeamFieldValue{}}, nil)

	resp := &resource.ReadResponse{State: teamFieldValuesTestState(t)}
	teamFieldValuesTestResource(mock).Read(context.Background(), resource.ReadRequest{State: teamFieldValuesTestState(t)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got teamFieldValuesResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.DefaultValue.IsNull())
	assert.Empty(t, got.Values.Elements())
	assert.True(t, got.FieldReferenceName.IsNull())
}

func TestTeamFieldValuesResource_Read_RemovesAMissingTeam(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(nil, teamFieldValuesTestNotFound())

	resp := &resource.ReadResponse{State: teamFieldValuesTestState(t)}
	teamFieldValuesTestResource(mock).Read(context.Background(), resource.ReadRequest{State: teamFieldValuesTestState(t)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the resource from state")
}

func TestTeamFieldValuesResource_Read_ReturnsOtherErrors(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(nil, errors.New("boom"))

	resp := &resource.ReadResponse{State: teamFieldValuesTestState(t)}
	teamFieldValuesTestResource(mock).Read(context.Background(), resource.ReadRequest{State: teamFieldValuesTestState(t)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "an error other than 404 must not drop the resource")
}

func TestTeamFieldValuesResource_Update_WritesTheChange(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	plan := teamFieldValuesTestPlanModel(t)
	set, diags := types.SetValueFrom(context.Background(), teamFieldValuesElementType, []teamFieldValuesElementModel{
		{Value: types.StringValue(teamFieldValuesTestWeb), IncludeChildren: types.BoolValue(false)},
	})
	require.False(t, diags.HasError())
	plan.Values = set
	want := teamFieldValuesTestWire(teamFieldValuesTestWeb, teamFieldValuesTestValue(teamFieldValuesTestWeb, false))
	patch := &adowork.TeamFieldValuesPatch{DefaultValue: converter.String(teamFieldValuesTestWeb), Values: want.Values}
	mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), teamFieldValuesTestUpdateArgs(patch)).Return(want, nil)
	mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(want, nil).Times(2)

	resp := &resource.UpdateResponse{State: teamFieldValuesTestState(t)}
	teamFieldValuesTestResource(mock).Update(context.Background(), resource.UpdateRequest{
		Plan:  teamFieldValuesTestPlan(t, plan),
		State: teamFieldValuesTestState(t),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got teamFieldValuesResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Len(t, got.Values.Elements(), 1)
}

func TestTeamFieldValuesResource_Delete_ClearsTheAreaPaths(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	empty := teamFieldValuesTestWire("")
	mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), teamFieldValuesTestUpdateArgs(teamFieldValuesClearPatch())).Return(empty, nil)
	mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(empty, nil).Times(2)

	resp := &resource.DeleteResponse{}
	teamFieldValuesTestResource(mock).Delete(context.Background(), resource.DeleteRequest{State: teamFieldValuesTestState(t)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestTeamFieldValuesResource_Delete_ATeamThatIsGoneIsSuccess(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), gomock.Any()).Return(nil, teamFieldValuesTestNotFound())

	resp := &resource.DeleteResponse{}
	teamFieldValuesTestResource(mock).Delete(context.Background(), resource.DeleteRequest{State: teamFieldValuesTestState(t)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestTeamFieldValuesResource_Delete_ReportsOtherErrors(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := &resource.DeleteResponse{}
	teamFieldValuesTestResource(mock).Delete(context.Background(), resource.DeleteRequest{State: teamFieldValuesTestState(t)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestTeamFieldValuesResource_ValidateConfig(t *testing.T) {
	element := func(value string, includeChildren bool) teamFieldValuesElementModel {
		return teamFieldValuesElementModel{Value: types.StringValue(value), IncludeChildren: types.BoolValue(includeChildren)}
	}
	tests := []struct {
		name     string
		def      string
		values   []teamFieldValuesElementModel
		wantFail string
	}{
		{name: "default among the values", def: teamFieldValuesTestWeb, values: []teamFieldValuesElementModel{element(teamFieldValuesTestRoot, false), element(teamFieldValuesTestWeb, true)}},
		{name: "default compares without regard to case", def: `fabrikam\web`, values: []teamFieldValuesElementModel{element(teamFieldValuesTestWeb, false)}},
		{name: "default missing from the values", def: `Fabrikam\Api`, values: []teamFieldValuesElementModel{element(teamFieldValuesTestWeb, false)}, wantFail: "Default is not one of the area paths"},
		{name: "an area path twice", def: teamFieldValuesTestWeb, values: []teamFieldValuesElementModel{element(teamFieldValuesTestWeb, false), element(`FABRIKAM\WEB`, true)}, wantFail: "Duplicate area path"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := teamFieldValuesTestSchema(t).Schema
			set, diags := types.SetValueFrom(context.Background(), teamFieldValuesElementType, tc.values)
			require.False(t, diags.HasError())
			cfg := tfsdk.Config{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
			model := teamFieldValuesResourceModel{
				ID: types.StringNull(), ProjectID: types.StringValue(teamFieldValuesTestProjectID), TeamID: types.StringValue(teamFieldValuesTestTeamID),
				DefaultValue: types.StringValue(tc.def), Values: set, FieldReferenceName: types.StringNull(),
			}
			state := tfsdk.State{Schema: s, Raw: cfg.Raw}
			require.False(t, state.Set(context.Background(), &model).HasError())
			cfg.Raw = state.Raw

			resp := &resource.ValidateConfigResponse{}
			NewTeamFieldValuesResource().(resource.ResourceWithValidateConfig).ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: cfg}, resp)
			if tc.wantFail == "" {
				assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				return
			}
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, tc.wantFail, resp.Diagnostics.Errors()[0].Summary())
		})
	}
}

func TestTeamFieldValuesResource_ImportState(t *testing.T) {
	s := teamFieldValuesTestSchema(t).Schema
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	NewTeamFieldValuesResource().(resource.ResourceWithImportState).ImportState(context.Background(),
		resource.ImportStateRequest{ID: teamFieldValuesTestProjectID + "/" + teamFieldValuesTestTeamID}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestTeamFieldValues_ParseImportID(t *testing.T) {
	project, team, err := teamFieldValuesParseImportID(teamFieldValuesTestProjectID + "/" + teamFieldValuesTestTeamID)
	require.NoError(t, err)
	assert.Equal(t, teamFieldValuesTestProjectID, project)
	assert.Equal(t, teamFieldValuesTestTeamID, team)
	for _, bad := range []string{"", "one", teamFieldValuesTestProjectID, "a/b", teamFieldValuesTestProjectID + "/" + teamFieldValuesTestTeamID + "/extra"} {
		_, _, err := teamFieldValuesParseImportID(bad)
		assert.Error(t, err, bad)
	}
}

func TestTeamFieldValues_Matches(t *testing.T) {
	patch := teamFieldValuesTestPatch()
	assert.True(t, teamFieldValuesMatches(teamFieldValuesTestServed(), patch))
	// Order and case do not matter.
	reordered := teamFieldValuesTestWire(`fabrikam\web`,
		teamFieldValuesTestValue(teamFieldValuesTestWeb, true),
		teamFieldValuesTestValue(`FABRIKAM`, false))
	assert.True(t, teamFieldValuesMatches(reordered, patch))
	// A different default, include_children or set of area paths does not match.
	assert.False(t, teamFieldValuesMatches(teamFieldValuesTestWire(teamFieldValuesTestRoot,
		teamFieldValuesTestValue(teamFieldValuesTestRoot, false), teamFieldValuesTestValue(teamFieldValuesTestWeb, true)), patch))
	assert.False(t, teamFieldValuesMatches(teamFieldValuesTestWire(teamFieldValuesTestWeb,
		teamFieldValuesTestValue(teamFieldValuesTestRoot, false), teamFieldValuesTestValue(teamFieldValuesTestWeb, false)), patch))
	assert.False(t, teamFieldValuesMatches(teamFieldValuesTestWire(teamFieldValuesTestWeb,
		teamFieldValuesTestValue(teamFieldValuesTestWeb, true)), patch))
	assert.False(t, teamFieldValuesMatches(nil, patch))
	assert.True(t, teamFieldValuesMatches(&adowork.TeamFieldValues{}, teamFieldValuesClearPatch()))
}

func TestTeamFieldValues_ExpandSortsAndDefaultsIncludeChildren(t *testing.T) {
	plan := teamFieldValuesTestPlanModel(t)
	patch, diags := teamFieldValuesExpand(context.Background(), plan.DefaultValue, plan.Values)
	require.False(t, diags.HasError())
	assert.Equal(t, teamFieldValuesTestPatch(), patch)
}

func TestTeamFieldValuesDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(teamFieldValuesTestServed(), nil)

	var schemaResp datasource.SchemaResponse
	NewTeamFieldValuesDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	s := schemaResp.Schema
	list, diags := types.ListValueFrom(context.Background(), teamFieldValuesElementType, []teamFieldValuesElementModel{})
	require.False(t, diags.HasError())
	cfgModel := teamFieldValuesDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue(teamFieldValuesTestProjectID), TeamID: types.StringValue(teamFieldValuesTestTeamID),
		DefaultValue: types.StringNull(), Values: list, FieldReferenceName: types.StringNull(),
	}
	cfg := tfsdk.Config{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	holder := tfsdk.State{Schema: s, Raw: cfg.Raw}
	require.False(t, holder.Set(context.Background(), &cfgModel).HasError())
	cfg.Raw = holder.Raw

	ds := &TeamFieldValuesDataSource{client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got teamFieldValuesDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, teamFieldValuesTestWeb, got.DefaultValue.ValueString())
	assert.Equal(t, "System.AreaPath", got.FieldReferenceName.ValueString())
	require.Len(t, got.Values.Elements(), 2)
	var elements []teamFieldValuesElementModel
	require.False(t, got.Values.ElementsAs(context.Background(), &elements, false).HasError())
	assert.Equal(t, teamFieldValuesTestRoot, elements[0].Value.ValueString(), "the service's order is kept")
	assert.True(t, elements[1].IncludeChildren.ValueBool())
}

func TestTeamFieldValuesDataSource_Read_ReportsAMissingTeam(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(nil, teamFieldValuesTestNotFound())

	var schemaResp datasource.SchemaResponse
	NewTeamFieldValuesDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	s := schemaResp.Schema
	list, _ := types.ListValueFrom(context.Background(), teamFieldValuesElementType, []teamFieldValuesElementModel{})
	cfgModel := teamFieldValuesDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue(teamFieldValuesTestProjectID), TeamID: types.StringValue(teamFieldValuesTestTeamID),
		DefaultValue: types.StringNull(), Values: list, FieldReferenceName: types.StringNull(),
	}
	holder := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, holder.Set(context.Background(), &cfgModel).HasError())

	ds := &TeamFieldValuesDataSource{client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: holder.Raw}}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Team not found", resp.Diagnostics.Errors()[0].Summary())
}
