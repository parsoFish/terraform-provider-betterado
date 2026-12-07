//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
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
	boardCardRulesTestProjectID = "6ddb680c-093d-4953-9561-2266eb7af800"
	boardCardRulesTestTeamID    = "11111111-2222-3333-4444-555555555555"
	boardCardRulesTestBoard     = "Stories"
)

func boardCardRulesTestSchema(t *testing.T) rschema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewBoardCardRulesResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp.Schema
}

func boardCardRulesTestResource(mock *azdosdkmocks.MockWorkClient) *BoardCardRulesResource {
	return &BoardCardRulesResource{
		client:         &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()},
		settleTimeout:  200 * time.Millisecond,
		settleInterval: 5 * time.Millisecond,
	}
}

// boardCardRulesTestPlannedRule builds a planned rule the way a plan holds it: the
// computed clauses unknown.
func boardCardRulesTestPlannedRule(kind, name, filter string, enabled bool, settings map[string]string) boardCardRulesRuleModel {
	m := boardCardRulesRuleModel{
		Kind:      types.StringValue(kind),
		Name:      types.StringValue(name),
		IsEnabled: types.BoolValue(enabled),
		Filter:    types.StringNull(),
		Clauses:   types.ListUnknown(types.ObjectType{AttrTypes: boardCardRulesClauseAttrTypes}),
		Settings:  types.MapNull(types.StringType),
	}
	if filter != "" {
		m.Filter = types.StringValue(filter)
	}
	if settings != nil {
		m.Settings, _ = types.MapValueFrom(context.Background(), types.StringType, settings)
	}
	return m
}

func boardCardRulesTestModel(t *testing.T, rules []boardCardRulesRuleModel) boardCardRulesResourceModel {
	t.Helper()
	m := boardCardRulesResourceModel{
		ID:        types.StringUnknown(),
		ProjectID: types.StringValue(boardCardRulesTestProjectID),
		TeamID:    types.StringValue(boardCardRulesTestTeamID),
		Board:     types.StringValue(boardCardRulesTestBoard),
		Rules:     types.ListNull(boardCardRulesRuleObjectType),
	}
	if rules != nil {
		list, diags := types.ListValueFrom(context.Background(), boardCardRulesRuleObjectType, rules)
		require.False(t, diags.HasError(), "%v", diags)
		m.Rules = list
	}
	return m
}

func boardCardRulesTestPlan(t *testing.T, m boardCardRulesResourceModel) tfsdk.Plan {
	t.Helper()
	s := boardCardRulesTestSchema(t)
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan
}

func boardCardRulesTestState(t *testing.T, m boardCardRulesResourceModel) tfsdk.State {
	t.Helper()
	s := boardCardRulesTestSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

// boardCardRulesTestServerRule is a rule as the service answers: isEnabled
// capitalised, the filter in the service's spelling, clauses derived from it.
func boardCardRulesTestServerRule(name, filter string, enabled string, settings map[string]string) adowork.Rule {
	r := adowork.Rule{
		Name:      converter.String(name),
		IsEnabled: converter.String(enabled),
		Settings:  &settings,
	}
	if filter != "" {
		r.Filter = converter.String(filter)
		r.Clauses = &[]adowork.FilterClause{{
			FieldName:       converter.String("System.Tags"),
			Index:           converter.Int(1),
			LogicalOperator: converter.String(""),
			Operator:        converter.String("CONTAINS"),
			Value:           converter.String("urgent"),
		}}
	}
	return r
}

func boardCardRulesTestServerAnswer(rules map[string][]adowork.Rule) *adowork.BoardCardRuleSettings {
	return &adowork.BoardCardRuleSettings{Rules: &rules}
}

func boardCardRulesTestDecode(t *testing.T, st tfsdk.State) boardCardRulesResourceModel {
	t.Helper()
	var m boardCardRulesResourceModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

func boardCardRulesTestRules(t *testing.T, m boardCardRulesResourceModel) []boardCardRulesRuleModel {
	t.Helper()
	var rules []boardCardRulesRuleModel
	require.False(t, m.Rules.ElementsAs(context.Background(), &rules, false).HasError())
	return rules
}

func boardCardRulesTestCreate(t *testing.T, r *BoardCardRulesResource, plan boardCardRulesResourceModel) *resource.CreateResponse {
	t.Helper()
	s := boardCardRulesTestSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: boardCardRulesTestPlan(t, plan)}, resp)
	return resp
}

func TestBoardCardRulesResource_Create_SendsRulesByKindAndBuildsStateFromTheWriteAnswer(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)

	var sent *adowork.BoardCardRuleSettings
	mock.EXPECT().UpdateBoardCardRuleSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.UpdateBoardCardRuleSettingsArgs) (*adowork.BoardCardRuleSettings, error) {
			assert.Equal(t, boardCardRulesTestProjectID, *args.Project)
			assert.Equal(t, boardCardRulesTestTeamID, *args.Team)
			assert.Equal(t, boardCardRulesTestBoard, *args.Board)
			sent = args.BoardCardRuleSettings
			return boardCardRulesTestServerAnswer(map[string][]adowork.Rule{
				"fill": {
					boardCardRulesTestServerRule("urgent", "[System.Tags] contains 'urgent'", "True", map[string]string{"background-color": "#ff0000"}),
					boardCardRulesTestServerRule("plain", "", "False", map[string]string{"title-color": "#000000"}),
				},
				"tagStyle": {boardCardRulesTestServerRule("blocked", "", "True", map[string]string{"background-color": "#00ff00"})},
			}), nil
		},
	)
	// The state is built from the write's own answer: no read follows it.
	mock.EXPECT().GetBoardCardRuleSettings(gomock.Any(), gomock.Any()).Times(0)

	plan := boardCardRulesTestModel(t, []boardCardRulesRuleModel{
		boardCardRulesTestPlannedRule("fill", "urgent", "[System.Tags] Contains 'urgent'", true, map[string]string{"background-color": "#ff0000"}),
		boardCardRulesTestPlannedRule("fill", "plain", "", false, map[string]string{"title-color": "#000000"}),
		boardCardRulesTestPlannedRule("tagStyle", "blocked", "", true, map[string]string{"background-color": "#00ff00"}),
	})
	resp := boardCardRulesTestCreate(t, boardCardRulesTestResource(mock), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	// Rules are filed by kind, in list order; clauses are never sent; a rule
	// always carries a settings object.
	require.NotNil(t, sent)
	require.NotNil(t, sent.Rules)
	fill := (*sent.Rules)["fill"]
	require.Len(t, fill, 2)
	assert.Equal(t, "urgent", *fill[0].Name)
	assert.Equal(t, "true", *fill[0].IsEnabled)
	assert.Equal(t, "[System.Tags] Contains 'urgent'", *fill[0].Filter)
	assert.Nil(t, fill[0].Clauses)
	assert.Equal(t, "plain", *fill[1].Name)
	assert.Equal(t, "false", *fill[1].IsEnabled)
	assert.Nil(t, fill[1].Filter)
	require.Len(t, (*sent.Rules)["tagStyle"], 1)

	state := boardCardRulesTestDecode(t, resp.State)
	assert.Equal(t, boardCardRulesTestProjectID+"/"+boardCardRulesTestTeamID+"/"+boardCardRulesTestBoard, state.ID.ValueString())
	rules := boardCardRulesTestRules(t, state)
	require.Len(t, rules, 3)
	// The service's respelling of the filter does not replace the practitioner's.
	assert.Equal(t, "[System.Tags] Contains 'urgent'", rules[0].Filter.ValueString())
	assert.True(t, rules[0].IsEnabled.ValueBool())
	assert.False(t, rules[1].IsEnabled.ValueBool())
	assert.True(t, rules[1].Filter.IsNull())
	assert.Equal(t, "tagStyle", rules[2].Kind.ValueString())

	var clauses []boardCardRulesClauseModel
	require.False(t, rules[0].Clauses.ElementsAs(context.Background(), &clauses, false).HasError())
	require.Len(t, clauses, 1)
	assert.Equal(t, "System.Tags", clauses[0].FieldName.ValueString())
	assert.Equal(t, int64(1), clauses[0].Index.ValueInt64())
	assert.Equal(t, "CONTAINS", clauses[0].Operator.ValueString())
	assert.Equal(t, "urgent", clauses[0].Value.ValueString())
	assert.Empty(t, rules[1].Clauses.Elements())
}

func TestBoardCardRulesResource_Create_EmptiesKindsTheConfigurationOmits(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateBoardCardRuleSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.UpdateBoardCardRuleSettingsArgs) (*adowork.BoardCardRuleSettings, error) {
			// A kind absent from the body would keep its old rules.
			rules := *args.BoardCardRuleSettings.Rules
			require.Contains(t, rules, "fill")
			require.Contains(t, rules, "tagStyle")
			assert.Empty(t, rules["fill"])
			assert.Len(t, rules["tagStyle"], 1)
			return boardCardRulesTestServerAnswer(map[string][]adowork.Rule{
				"tagStyle": {boardCardRulesTestServerRule("blocked", "", "True", map[string]string{"background-color": "#00ff00"})},
			}), nil
		},
	)
	plan := boardCardRulesTestModel(t, []boardCardRulesRuleModel{
		boardCardRulesTestPlannedRule("tagStyle", "blocked", "", true, map[string]string{"background-color": "#00ff00"}),
	})
	resp := boardCardRulesTestCreate(t, boardCardRulesTestResource(mock), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestBoardCardRulesResource_Create_NullRulesStaysNullWhenBoardHasNone(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(boardCardRulesTestServerAnswer(map[string][]adowork.Rule{}), nil)

	resp := boardCardRulesTestCreate(t, boardCardRulesTestResource(mock), boardCardRulesTestModel(t, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, boardCardRulesTestDecode(t, resp.State).Rules.IsNull())
}

// The service is eventually consistent: an answer to the write that still shows
// the old rules is read again until it shows the new ones.
func TestBoardCardRulesResource_Create_StaleAnswerIsReadAgainUntilItSettles(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	old := boardCardRulesTestServerAnswer(map[string][]adowork.Rule{
		"fill": {boardCardRulesTestServerRule("old-name", "", "True", map[string]string{"title-color": "#111111"})},
	})
	fresh := boardCardRulesTestServerAnswer(map[string][]adowork.Rule{
		"fill": {boardCardRulesTestServerRule("new-name", "", "True", map[string]string{"title-color": "#222222"})},
	})
	mock.EXPECT().UpdateBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(old, nil)
	gomock.InOrder(
		mock.EXPECT().GetBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(old, nil),
		mock.EXPECT().GetBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(old, nil),
		mock.EXPECT().GetBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(fresh, nil),
	)

	plan := boardCardRulesTestModel(t, []boardCardRulesRuleModel{
		boardCardRulesTestPlannedRule("fill", "new-name", "", true, map[string]string{"title-color": "#222222"}),
	})
	resp := boardCardRulesTestCreate(t, boardCardRulesTestResource(mock), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	rules := boardCardRulesTestRules(t, boardCardRulesTestDecode(t, resp.State))
	require.Len(t, rules, 1)
	assert.Equal(t, "new-name", rules[0].Name.ValueString())
	assert.Equal(t, "#222222", boardCardRulesTestMapValue(t, rules[0].Settings, "title-color"))
}

func TestBoardCardRulesResource_Create_StaleAnswerThatNeverSettlesIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	old := boardCardRulesTestServerAnswer(map[string][]adowork.Rule{})
	mock.EXPECT().UpdateBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(old, nil)
	mock.EXPECT().GetBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(old, nil).AnyTimes()

	plan := boardCardRulesTestModel(t, []boardCardRulesRuleModel{
		boardCardRulesTestPlannedRule("fill", "new-name", "", true, map[string]string{"title-color": "#222222"}),
	})
	resp := boardCardRulesTestCreate(t, boardCardRulesTestResource(mock), plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "still shows no rules")
}

func TestBoardCardRulesResource_Create_ContextCancelStopsTheWait(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	old := boardCardRulesTestServerAnswer(map[string][]adowork.Rule{})
	mock.EXPECT().UpdateBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(old, nil)
	mock.EXPECT().GetBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(old, nil).AnyTimes()

	r := boardCardRulesTestResource(mock)
	r.settleTimeout = time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	plan := boardCardRulesTestModel(t, []boardCardRulesRuleModel{
		boardCardRulesTestPlannedRule("fill", "n", "", true, map[string]string{"title-color": "#222222"}),
	})
	s := boardCardRulesTestSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: boardCardRulesTestPlan(t, plan)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "deadline exceeded")
}

func TestBoardCardRulesResource_Create_WriteErrorIsReturned(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF1530017: The card rules are invalid"))

	plan := boardCardRulesTestModel(t, []boardCardRulesRuleModel{
		boardCardRulesTestPlannedRule("fill", "n", "[System.Priority] = 1", true, map[string]string{"title-color": "#222222"}),
	})
	resp := boardCardRulesTestCreate(t, boardCardRulesTestResource(mock), plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "TF1530017")
}

func TestBoardCardRulesResource_Update_BuildsStateFromTheWriteAnswer(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(boardCardRulesTestServerAnswer(map[string][]adowork.Rule{
		"fill": {boardCardRulesTestServerRule("renamed", "[System.Tags] contains 'urgent'", "False", map[string]string{"title-color": "#333333"})},
	}), nil)
	mock.EXPECT().GetBoardCardRuleSettings(gomock.Any(), gomock.Any()).Times(0)

	plan := boardCardRulesTestModel(t, []boardCardRulesRuleModel{
		boardCardRulesTestPlannedRule("fill", "renamed", "[System.Tags] contains 'urgent'", false, map[string]string{"title-color": "#333333"}),
	})
	plan.ID = types.StringValue(boardCardRulesID(boardCardRulesTestProjectID, boardCardRulesTestTeamID, boardCardRulesTestBoard))
	s := boardCardRulesTestSchema(t)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	boardCardRulesTestResource(mock).Update(context.Background(), resource.UpdateRequest{Plan: boardCardRulesTestPlan(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	rules := boardCardRulesTestRules(t, boardCardRulesTestDecode(t, resp.State))
	require.Len(t, rules, 1)
	assert.Equal(t, "renamed", rules[0].Name.ValueString())
	assert.False(t, rules[0].IsEnabled.ValueBool())
}

func boardCardRulesTestReadState(t *testing.T, rules []boardCardRulesRuleModel) tfsdk.State {
	t.Helper()
	m := boardCardRulesTestModel(t, rules)
	m.ID = types.StringValue(boardCardRulesID(boardCardRulesTestProjectID, boardCardRulesTestTeamID, boardCardRulesTestBoard))
	return boardCardRulesTestState(t, m)
}

func boardCardRulesTestRead(t *testing.T, r *BoardCardRulesResource, st tfsdk.State) *resource.ReadResponse {
	t.Helper()
	resp := &resource.ReadResponse{State: st}
	r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
	return resp
}

func TestBoardCardRulesResource_Read_FlattensAndKeepsTheOrderOfKinds(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(boardCardRulesTestServerAnswer(map[string][]adowork.Rule{
		"fill":     {boardCardRulesTestServerRule("a", "[System.Tags] contains 'urgent'", "True", map[string]string{"title-color": "#000000"})},
		"tagStyle": {boardCardRulesTestServerRule("b", "", "True", map[string]string{"background-color": "#ffffff"})},
	}), nil)

	// The state lists the tag style rule first, as the practitioner wrote it.
	st := boardCardRulesTestReadState(t, []boardCardRulesRuleModel{
		boardCardRulesTestPlannedRule("tagStyle", "b", "", true, map[string]string{"background-color": "#ffffff"}),
		boardCardRulesTestPlannedRule("fill", "a", "[System.Tags] CONTAINS 'urgent'", true, map[string]string{"title-color": "#000000"}),
	})
	resp := boardCardRulesTestRead(t, boardCardRulesTestResource(mock), st)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	rules := boardCardRulesTestRules(t, boardCardRulesTestDecode(t, resp.State))
	require.Len(t, rules, 2)
	assert.Equal(t, "tagStyle", rules[0].Kind.ValueString())
	assert.Equal(t, "fill", rules[1].Kind.ValueString())
	assert.Equal(t, "[System.Tags] CONTAINS 'urgent'", rules[1].Filter.ValueString(), "a respelled filter keeps the state's spelling")
}

func TestBoardCardRulesResource_Read_DriftedFilterIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(boardCardRulesTestServerAnswer(map[string][]adowork.Rule{
		"fill": {boardCardRulesTestServerRule("a", "[System.Tags] contains 'other'", "True", map[string]string{"title-color": "#000000"})},
	}), nil)
	st := boardCardRulesTestReadState(t, []boardCardRulesRuleModel{
		boardCardRulesTestPlannedRule("fill", "a", "[System.Tags] Contains 'urgent'", true, map[string]string{"title-color": "#000000"}),
	})
	resp := boardCardRulesTestRead(t, boardCardRulesTestResource(mock), st)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	rules := boardCardRulesTestRules(t, boardCardRulesTestDecode(t, resp.State))
	assert.Equal(t, "[System.Tags] contains 'other'", rules[0].Filter.ValueString())
}

func TestBoardCardRulesResource_Read_NotFoundRemovesTheResource(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	notFound := http.StatusNotFound
	mock.EXPECT().GetBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &notFound})

	resp := boardCardRulesTestRead(t, boardCardRulesTestResource(mock), boardCardRulesTestReadState(t, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means the board is gone: the resource leaves the state")
}

func TestBoardCardRulesResource_Read_OtherErrorsAreNotTreatedAsGone(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	forbidden := http.StatusForbidden
	mock.EXPECT().GetBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &forbidden})

	resp := boardCardRulesTestRead(t, boardCardRulesTestResource(mock), boardCardRulesTestReadState(t, nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

func TestBoardCardRulesResource_Read_BadEnabledFlagIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(boardCardRulesTestServerAnswer(map[string][]adowork.Rule{
		"fill": {boardCardRulesTestServerRule("a", "", "maybe", map[string]string{"title-color": "#000000"})},
	}), nil)
	resp := boardCardRulesTestRead(t, boardCardRulesTestResource(mock), boardCardRulesTestReadState(t, nil))
	require.True(t, resp.Diagnostics.HasError())
}

func boardCardRulesTestDelete(t *testing.T, r *BoardCardRulesResource, st tfsdk.State) *resource.DeleteResponse {
	t.Helper()
	resp := &resource.DeleteResponse{State: st}
	r.Delete(context.Background(), resource.DeleteRequest{State: st}, resp)
	return resp
}

func TestBoardCardRulesResource_Delete_EmptiesEveryKind(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateBoardCardRuleSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.UpdateBoardCardRuleSettingsArgs) (*adowork.BoardCardRuleSettings, error) {
			rules := *args.BoardCardRuleSettings.Rules
			assert.Equal(t, []adowork.Rule{}, rules["fill"])
			assert.Equal(t, []adowork.Rule{}, rules["tagStyle"])
			assert.Equal(t, []adowork.Rule{}, rules["future"], "a kind found in state is emptied as well")
			assert.Len(t, rules, 3)
			return boardCardRulesTestServerAnswer(map[string][]adowork.Rule{}), nil
		},
	)
	st := boardCardRulesTestReadState(t, []boardCardRulesRuleModel{
		boardCardRulesTestPlannedRule("future", "a", "", true, map[string]string{"title-color": "#000000"}),
	})
	resp := boardCardRulesTestDelete(t, boardCardRulesTestResource(mock), st)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestBoardCardRulesResource_Delete_AlreadyGoneIsFine(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	notFound := http.StatusNotFound
	mock.EXPECT().UpdateBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &notFound})
	resp := boardCardRulesTestDelete(t, boardCardRulesTestResource(mock), boardCardRulesTestReadState(t, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestBoardCardRulesResource_Delete_OtherErrorIsReturned(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := boardCardRulesTestDelete(t, boardCardRulesTestResource(mock), boardCardRulesTestReadState(t, nil))
	require.True(t, resp.Diagnostics.HasError())
}

func TestBoardCardRulesResource_ImportState(t *testing.T) {
	s := boardCardRulesTestSchema(t)
	r := NewBoardCardRulesResource()
	importID := boardCardRulesTestProjectID + "/" + boardCardRulesTestTeamID + "/Stories"
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: importID}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	m := boardCardRulesTestDecode(t, resp.State)
	assert.Equal(t, importID, m.ID.ValueString())
	assert.Equal(t, boardCardRulesTestProjectID, m.ProjectID.ValueString())
	assert.Equal(t, boardCardRulesTestTeamID, m.TeamID.ValueString())
	assert.Equal(t, "Stories", m.Board.ValueString())

	for _, bad := range []string{"", "a/b", "a/b/c/d", "a//c"} {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
		r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "id %q", bad)
	}
}

func boardCardRulesTestMapValue(t *testing.T, m types.Map, key string) string {
	t.Helper()
	v, ok := m.Elements()[key].(types.String)
	require.True(t, ok, "settings has no key %q", key)
	return v.ValueString()
}
