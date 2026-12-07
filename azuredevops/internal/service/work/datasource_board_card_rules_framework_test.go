//go:build all || work

package work

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func boardCardRulesDSTestSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewBoardCardRulesDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp.Schema
}

func boardCardRulesDSTestRead(t *testing.T, mock *azdosdkmocks.MockWorkClient) *datasource.ReadResponse {
	t.Helper()
	s := boardCardRulesDSTestSchema(t)
	obj := s.Type().TerraformType(context.Background()).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for k, typ := range obj.AttributeTypes {
		vals[k] = tftypes.NewValue(typ, nil)
	}
	vals["project_id"] = tftypes.NewValue(tftypes.String, boardCardRulesTestProjectID)
	vals["team_id"] = tftypes.NewValue(tftypes.String, boardCardRulesTestTeamID)
	vals["board"] = tftypes.NewValue(tftypes.String, boardCardRulesTestBoard)

	d := &BoardCardRulesDataSource{client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(obj, nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: tftypes.NewValue(obj, vals)}}, resp)
	return resp
}

func TestBoardCardRulesDataSource_Read_FlattensEveryField(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoardCardRuleSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.GetBoardCardRuleSettingsArgs) (*adowork.BoardCardRuleSettings, error) {
			assert.Equal(t, boardCardRulesTestProjectID, *args.Project)
			assert.Equal(t, boardCardRulesTestTeamID, *args.Team)
			assert.Equal(t, boardCardRulesTestBoard, *args.Board)
			return boardCardRulesTestServerAnswer(map[string][]adowork.Rule{
				"tagStyle": {boardCardRulesTestServerRule("t", "", "False", map[string]string{"background-color": "#ffffff"})},
				"fill":     {boardCardRulesTestServerRule("f", "[System.Tags] contains 'urgent'", "True", map[string]string{"title-color": "#000000"})},
			}), nil
		},
	)

	resp := boardCardRulesDSTestRead(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state boardCardRulesDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, boardCardRulesTestProjectID+"/"+boardCardRulesTestTeamID+"/Stories", state.ID.ValueString())

	var rules []boardCardRulesRuleModel
	require.False(t, state.Rules.ElementsAs(context.Background(), &rules, false).HasError())
	require.Len(t, rules, 2)
	assert.Equal(t, "fill", rules[0].Kind.ValueString())
	assert.Equal(t, "f", rules[0].Name.ValueString())
	assert.True(t, rules[0].IsEnabled.ValueBool())
	assert.Equal(t, "[System.Tags] contains 'urgent'", rules[0].Filter.ValueString())
	assert.Equal(t, "#000000", boardCardRulesTestMapValue(t, rules[0].Settings, "title-color"))
	var clauses []boardCardRulesClauseModel
	require.False(t, rules[0].Clauses.ElementsAs(context.Background(), &clauses, false).HasError())
	require.Len(t, clauses, 1)
	assert.Equal(t, "System.Tags", clauses[0].FieldName.ValueString())
	assert.Equal(t, int64(1), clauses[0].Index.ValueInt64())
	assert.Equal(t, "CONTAINS", clauses[0].Operator.ValueString())
	assert.Equal(t, "urgent", clauses[0].Value.ValueString())
	assert.Equal(t, "tagStyle", rules[1].Kind.ValueString())
	assert.False(t, rules[1].IsEnabled.ValueBool())
}

func TestBoardCardRulesDataSource_Read_NoRulesIsAnEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(boardCardRulesTestServerAnswer(map[string][]adowork.Rule{}), nil)
	resp := boardCardRulesDSTestRead(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state boardCardRulesDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.False(t, state.Rules.IsNull())
	assert.Empty(t, state.Rules.Elements())
}

func TestBoardCardRulesDataSource_Read_ServiceErrorNamesTheBoard(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoardCardRuleSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF400497: backlog iteration"))
	resp := boardCardRulesDSTestRead(t, mock)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Stories")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "TF400497")
}
