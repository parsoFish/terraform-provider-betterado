//go:build all || work

package work

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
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
	taskboardCardRulesTestProjectID = "6ddb680c-093d-4953-9561-2266eb7af800"
	taskboardCardRulesTestTeamID    = "11111111-2222-3333-4444-555555555555"
)

var taskboardCardRulesTestRuleObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"kind":       types.StringType,
	"name":       types.StringType,
	"is_enabled": types.BoolType,
	"filter":     types.StringType,
	"settings":   types.MapType{ElemType: types.StringType},
}}

func taskboardCardRulesTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewTaskboardCardRulesResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func taskboardCardRulesTestRule(kind, name, filter string, enabled *bool, settings map[string]string) taskboardCardRulesRuleModel {
	m := taskboardCardRulesRuleModel{
		Kind:      types.StringValue(kind),
		Name:      types.StringValue(name),
		IsEnabled: types.BoolNull(),
		Filter:    types.StringNull(),
		Settings:  types.MapNull(types.StringType),
	}
	if enabled != nil {
		m.IsEnabled = types.BoolValue(*enabled)
	}
	if filter != "" {
		m.Filter = types.StringValue(filter)
	}
	if settings != nil {
		m.Settings, _ = types.MapValueFrom(context.Background(), types.StringType, settings)
	}
	return m
}

func taskboardCardRulesTestList(t *testing.T, rules ...taskboardCardRulesRuleModel) types.List {
	t.Helper()
	list, diags := types.ListValueFrom(context.Background(), taskboardCardRulesTestRuleObjectType, rules)
	require.False(t, diags.HasError(), "%v", diags)
	return list
}

func taskboardCardRulesTestPlan(t *testing.T, rules ...taskboardCardRulesRuleModel) tfsdk.Plan {
	t.Helper()
	s := taskboardCardRulesTestSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	model := taskboardCardRulesModel{
		ID:        types.StringUnknown(),
		ProjectID: types.StringValue(taskboardCardRulesTestProjectID),
		TeamID:    types.StringValue(taskboardCardRulesTestTeamID),
		Rules:     taskboardCardRulesTestList(t, rules...),
	}
	require.False(t, plan.Set(context.Background(), &model).HasError())
	return plan
}

func taskboardCardRulesTestEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	s := taskboardCardRulesTestSchema(t).Schema
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

func taskboardCardRulesTestResource(mock *azdosdkmocks.MockWorkClient) *TaskboardCardRulesResource {
	return &TaskboardCardRulesResource{client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()}}
}

func TestTaskboardCardRulesResource_Schema(t *testing.T) {
	s := taskboardCardRulesTestSchema(t).Schema
	for _, n := range []string{"project_id", "team_id", "rules"} {
		require.Contains(t, s.Attributes, n)
		assert.True(t, s.Attributes[n].IsRequired(), n)
	}
	require.Contains(t, s.Attributes, "id")
	assert.True(t, s.Attributes["id"].IsComputed())
}

func TestTaskboardCardRulesExpand_GroupsRulesByKindKeepingOrder(t *testing.T) {
	off := false
	rules := taskboardCardRulesTestList(
		t,
		taskboardCardRulesTestRule("fill", "Urgent", "[System.Tags] contains 'urgent'", nil, map[string]string{"background-color": "#ffcccc"}),
		taskboardCardRulesTestRule("tagStyle", "blocked", "", nil, map[string]string{"background-color": "#ccffcc"}),
		taskboardCardRulesTestRule("fill", "Active", "[System.State] = 'Active'", &off, nil),
	)
	got, diags := taskboardCardRulesExpand(context.Background(), rules)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, map[string][]adowork.Rule{
		"fill": {
			{
				Name: converter.String("Urgent"), IsEnabled: converter.String("true"),
				Filter:   converter.String("[System.Tags] contains 'urgent'"),
				Settings: &map[string]string{"background-color": "#ffcccc"},
			},
			// The service refuses a rule with no settings object, so an empty one is sent.
			{
				Name: converter.String("Active"), IsEnabled: converter.String("false"),
				Filter:   converter.String("[System.State] = 'Active'"),
				Settings: &map[string]string{},
			},
		},
		"tagStyle": {
			{
				Name: converter.String("blocked"), IsEnabled: converter.String("true"),
				Settings: &map[string]string{"background-color": "#ccffcc"},
			},
		},
	}, got)
}

func TestTaskboardCardRulesValidate_ATagColourRuleTakesNoFilter(t *testing.T) {
	require.NoError(t, taskboardCardRulesValidate([]taskboardCardRulesRuleModel{
		taskboardCardRulesTestRule("fill", "Urgent", "[System.Tags] contains 'urgent'", nil, nil),
		taskboardCardRulesTestRule("tagStyle", "blocked", "", nil, nil),
	}))

	err := taskboardCardRulesValidate([]taskboardCardRulesRuleModel{
		taskboardCardRulesTestRule("tagStyle", "blocked", "[System.Tags] contains 'blocked'", nil, nil),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "rules[0]")

	// A filter not known until apply is left to the service.
	unknown := taskboardCardRulesTestRule("tagStyle", "blocked", "", nil, nil)
	unknown.Filter = types.StringUnknown()
	require.NoError(t, taskboardCardRulesValidate([]taskboardCardRulesRuleModel{unknown}))
}

func TestTaskboardCardRulesResource_Create_SendsTheRulesAndStoresThePlan(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTaskboardCardRuleSettings(gomock.Any(), adowork.UpdateTaskboardCardRuleSettingsArgs{
		BoardCardRuleSettings: &adowork.BoardCardRuleSettings{Rules: &map[string][]adowork.Rule{
			"fill": {{
				Name: converter.String("Urgent"), IsEnabled: converter.String("true"),
				Filter:   converter.String("[System.Tags] contains 'urgent'"),
				Settings: &map[string]string{"background-color": "#ffcccc"},
			}},
		}},
		Project: converter.String(taskboardCardRulesTestProjectID),
		Team:    converter.String(taskboardCardRulesTestTeamID),
	}).Return(nil)

	plan := taskboardCardRulesTestPlan(t,
		taskboardCardRulesTestRule("fill", "Urgent", "[System.Tags] contains 'urgent'", nil, map[string]string{"background-color": "#ffcccc"}))
	resp := &resource.CreateResponse{State: taskboardCardRulesTestEmptyState(t)}
	taskboardCardRulesTestResource(mock).Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got taskboardCardRulesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, taskboardCardRulesTestProjectID+"/"+taskboardCardRulesTestTeamID, got.ID.ValueString())
	models, diags := taskboardCardRulesModels(context.Background(), got.Rules)
	require.False(t, diags.HasError())
	require.Len(t, models, 1)
	assert.Equal(t, "Urgent", models[0].Name.ValueString())
}

func TestTaskboardCardRulesResource_Create_APIErrorLeavesNoState(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTaskboardCardRuleSettings(gomock.Any(), gomock.Any()).Return(errors.New("VS402894: refused"))

	plan := taskboardCardRulesTestPlan(t, taskboardCardRulesTestRule("fill", "Urgent", "", nil, nil))
	resp := &resource.CreateResponse{State: taskboardCardRulesTestEmptyState(t)}
	taskboardCardRulesTestResource(mock).Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "VS402894")
	assert.True(t, resp.State.Raw.IsNull(), "a failed write must not leave state")
}

func TestTaskboardCardRulesResource_Update_SendsTheNewRules(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTaskboardCardRuleSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.UpdateTaskboardCardRuleSettingsArgs) error {
			rules := *args.BoardCardRuleSettings.Rules
			require.Len(t, rules["tagStyle"], 1)
			assert.Equal(t, "blocked", *rules["tagStyle"][0].Name)
			return nil
		},
	)

	plan := taskboardCardRulesTestPlan(t, taskboardCardRulesTestRule("tagStyle", "blocked", "", nil, map[string]string{"background-color": "#ccffcc"}))
	resp := &resource.UpdateResponse{State: taskboardCardRulesTestEmptyState(t)}
	taskboardCardRulesTestResource(mock).Update(context.Background(), resource.UpdateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, resp.State.Raw.IsNull())
}

// A write-only resource calls the service on neither read nor delete: the mock
// has no expectation, so any call fails the test.
func TestTaskboardCardRulesResource_ReadAndDeleteDoNotCallTheService(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	r := taskboardCardRulesTestResource(mock)

	state := taskboardCardRulesTestEmptyState(t)
	model := taskboardCardRulesModel{
		ID:        types.StringValue(taskboardCardRulesID(taskboardCardRulesTestProjectID, taskboardCardRulesTestTeamID)),
		ProjectID: types.StringValue(taskboardCardRulesTestProjectID),
		TeamID:    types.StringValue(taskboardCardRulesTestTeamID),
		Rules:     taskboardCardRulesTestList(t, taskboardCardRulesTestRule("fill", "Urgent", "", nil, nil)),
	}
	require.False(t, state.Set(context.Background(), &model).HasError())

	readResp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, readResp)
	require.False(t, readResp.Diagnostics.HasError())
	assert.False(t, readResp.State.Raw.IsNull(), "read must keep the state")

	deleteResp := &resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, deleteResp)
	require.False(t, deleteResp.Diagnostics.HasError())
}
