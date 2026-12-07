//go:build all || work

package work

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	teamBacklogConfigurationTestProjectID = "6ddb680c-093d-4953-9561-2266eb7af800"
	teamBacklogConfigurationTestTeamID    = "11111111-2222-3333-4444-555555555555"
)

func teamBacklogConfigurationTestSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewTeamBacklogConfigurationDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func teamBacklogConfigurationTestRead(t *testing.T, mock *azdosdkmocks.MockWorkClient) *datasource.ReadResponse {
	t.Helper()
	s := teamBacklogConfigurationTestSchema(t)
	raw := tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
	st := tfsdk.State{Schema: s, Raw: raw}
	require.False(t, st.SetAttribute(context.Background(), path.Root("project_id"), teamBacklogConfigurationTestProjectID).HasError())
	require.False(t, st.SetAttribute(context.Background(), path.Root("team_id"), teamBacklogConfigurationTestTeamID).HasError())

	d := &TeamBacklogConfigurationDataSource{client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: st.Raw}}, resp)
	return resp
}

func teamBacklogConfigurationTestLevel(id, name string, rank int, kind adowork.BacklogType) *adowork.BacklogLevelConfiguration {
	return &adowork.BacklogLevelConfiguration{
		Id:                  converter.String(id),
		Name:                converter.String(name),
		Rank:                converter.Int(rank),
		Type:                &kind,
		Color:               converter.String("FF0098C7"),
		IsHidden:            converter.Bool(false),
		WorkItemCountLimit:  converter.Int(1000),
		DefaultWorkItemType: &workitemtracking.WorkItemTypeReference{Name: converter.String("User Story"), Url: converter.String("https://x/wit/User Story")},
		WorkItemTypes: &[]workitemtracking.WorkItemTypeReference{
			{Name: converter.String("User Story")},
			{Name: converter.String("Bug")},
		},
		AddPanelFields: &[]workitemtracking.WorkItemFieldReference{
			{ReferenceName: converter.String("System.Title"), Name: converter.String("Title"), Url: converter.String("https://x/Title")},
		},
		ColumnFields: &[]adowork.BacklogColumn{
			{
				ColumnFieldReference: &workitemtracking.WorkItemFieldReference{ReferenceName: converter.String("System.State"), Name: converter.String("State")},
				Width:                converter.Int(100),
			},
		},
	}
}

func teamBacklogConfigurationTestResponse() *adowork.BacklogConfiguration {
	bugs := adowork.BugsBehaviorValues.AsTasks
	return &adowork.BacklogConfiguration{
		BacklogFields:            &adowork.BacklogFields{TypeFields: &map[string]string{"Order": "Microsoft.VSTS.Common.StackRank", "Effort": "Microsoft.VSTS.Scheduling.StoryPoints"}},
		BugsBehavior:             &bugs,
		HiddenBacklogs:           &[]string{"Microsoft.EpicCategory"},
		IsBugsBehaviorConfigured: converter.Bool(true),
		PortfolioBacklogs: &[]adowork.BacklogLevelConfiguration{
			*teamBacklogConfigurationTestLevel("Microsoft.EpicCategory", "Epics", 4, adowork.BacklogTypeValues.Portfolio),
			*teamBacklogConfigurationTestLevel("Microsoft.FeatureCategory", "Features", 3, adowork.BacklogTypeValues.Portfolio),
		},
		RequirementBacklog: teamBacklogConfigurationTestLevel("Microsoft.RequirementCategory", "Stories", 2, adowork.BacklogTypeValues.Requirement),
		TaskBacklog:        teamBacklogConfigurationTestLevel("Microsoft.TaskCategory", "Tasks", 1, adowork.BacklogTypeValues.Task),
		Url:                converter.String("https://x/_apis/work/backlogconfiguration"),
		WorkItemTypeMappedStates: &[]adowork.WorkItemTypeStateInfo{
			{WorkItemTypeName: converter.String("Task"), States: &map[string]string{"New": "Proposed", "Closed": "Completed"}},
			{WorkItemTypeName: converter.String("Bug"), States: &map[string]string{"Resolved": "Resolved"}},
		},
	}
}

func TestTeamBacklogConfigurationDataSource_Schema(t *testing.T) {
	s := teamBacklogConfigurationTestSchema(t)
	for _, n := range []string{"project_id", "team_id"} {
		require.Contains(t, s.Attributes, n)
		assert.True(t, s.Attributes[n].IsRequired(), n)
	}
	for _, n := range []string{
		"id", "backlog_fields", "bugs_behavior", "hidden_backlogs", "is_bugs_behavior_configured",
		"portfolio_backlogs", "requirement_backlog", "task_backlog", "work_item_type_mapped_states",
	} {
		require.Contains(t, s.Attributes, n, n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
		assert.False(t, s.Attributes[n].IsOptional(), n)
	}
}

func TestTeamBacklogConfigurationDataSource_Read_FlattensEveryField(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBacklogConfigurations(gomock.Any(), adowork.GetBacklogConfigurationsArgs{
		Project: converter.String(teamBacklogConfigurationTestProjectID),
		Team:    converter.String(teamBacklogConfigurationTestTeamID),
	}).Return(teamBacklogConfigurationTestResponse(), nil)

	resp := teamBacklogConfigurationTestRead(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got teamBacklogConfigurationModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, teamBacklogConfigurationTestProjectID+"/"+teamBacklogConfigurationTestTeamID, got.ID.ValueString())
	assert.Equal(t, "asTasks", got.BugsBehavior.ValueString())
	assert.True(t, got.IsBugsBehaviorConfigured.ValueBool())

	var hidden []string
	require.False(t, got.HiddenBacklogs.ElementsAs(context.Background(), &hidden, false).HasError())
	assert.Equal(t, []string{"Microsoft.EpicCategory"}, hidden)

	var fields teamBacklogConfigurationFieldsModel
	require.False(t, got.BacklogFields.As(context.Background(), &fields, basetypes.ObjectAsOptions{}).HasError())
	var typeFields map[string]string
	require.False(t, fields.TypeFields.ElementsAs(context.Background(), &typeFields, false).HasError())
	assert.Equal(t, "Microsoft.VSTS.Common.StackRank", typeFields["Order"])
	assert.Equal(t, "Microsoft.VSTS.Scheduling.StoryPoints", typeFields["Effort"])

	var portfolio []teamBacklogConfigurationLevelModel
	require.False(t, got.PortfolioBacklogs.ElementsAs(context.Background(), &portfolio, false).HasError())
	require.Len(t, portfolio, 2)
	assert.Equal(t, "Microsoft.EpicCategory", portfolio[0].ID.ValueString())
	assert.Equal(t, "portfolio", portfolio[0].Type.ValueString())
	assert.Equal(t, int64(3), portfolio[1].Rank.ValueInt64())

	var req teamBacklogConfigurationLevelModel
	require.False(t, got.RequirementBacklog.As(context.Background(), &req, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "Stories", req.Name.ValueString())
	assert.Equal(t, "requirement", req.Type.ValueString())
	assert.Equal(t, "FF0098C7", req.Color.ValueString())
	assert.False(t, req.IsHidden.ValueBool())
	assert.False(t, req.IsHidden.IsNull())
	assert.Equal(t, int64(1000), req.WorkItemCountLimit.ValueInt64())

	var def teamBacklogConfigurationWorkItemTypeModel
	require.False(t, req.DefaultWorkItemType.As(context.Background(), &def, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "User Story", def.Name.ValueString())

	var wits []teamBacklogConfigurationWorkItemTypeModel
	require.False(t, req.WorkItemTypes.ElementsAs(context.Background(), &wits, false).HasError())
	require.Len(t, wits, 2)
	assert.Equal(t, "Bug", wits[1].Name.ValueString())

	var panel []teamBacklogConfigurationFieldModel
	require.False(t, req.AddPanelFields.ElementsAs(context.Background(), &panel, false).HasError())
	require.Len(t, panel, 1)
	assert.Equal(t, "System.Title", panel[0].ReferenceName.ValueString())

	var cols []teamBacklogConfigurationColumnModel
	require.False(t, req.ColumnFields.ElementsAs(context.Background(), &cols, false).HasError())
	require.Len(t, cols, 1)
	assert.Equal(t, "System.State", cols[0].FieldReferenceName.ValueString())
	assert.Equal(t, int64(100), cols[0].Width.ValueInt64())

	var task teamBacklogConfigurationLevelModel
	require.False(t, got.TaskBacklog.As(context.Background(), &task, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "Tasks", task.Name.ValueString())
	assert.Equal(t, "task", task.Type.ValueString())

	var mapped []teamBacklogConfigurationMappedStatesModel
	require.False(t, got.WorkItemTypeMappedStates.ElementsAs(context.Background(), &mapped, false).HasError())
	require.Len(t, mapped, 2)
	assert.Equal(t, "Task", mapped[0].WorkItemTypeName.ValueString())
	var states map[string]string
	require.False(t, mapped[0].States.ElementsAs(context.Background(), &states, false).HasError())
	assert.Equal(t, map[string]string{"New": "Proposed", "Closed": "Completed"}, states)
}

func TestTeamBacklogConfigurationDataSource_Read_MissingPartsAreNullOrEmpty(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBacklogConfigurations(gomock.Any(), gomock.Any()).Return(&adowork.BacklogConfiguration{
		TaskBacklog: &adowork.BacklogLevelConfiguration{Id: converter.String("Microsoft.TaskCategory")},
	}, nil)

	resp := teamBacklogConfigurationTestRead(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got teamBacklogConfigurationModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.BugsBehavior.IsNull())
	assert.True(t, got.IsBugsBehaviorConfigured.IsNull())
	assert.True(t, got.RequirementBacklog.IsNull())
	assert.True(t, got.BacklogFields.IsNull())
	assert.False(t, got.HiddenBacklogs.IsNull())
	assert.Empty(t, got.HiddenBacklogs.Elements())
	assert.False(t, got.PortfolioBacklogs.IsNull())
	assert.Empty(t, got.PortfolioBacklogs.Elements())
	assert.False(t, got.WorkItemTypeMappedStates.IsNull())
	assert.Empty(t, got.WorkItemTypeMappedStates.Elements())

	var task teamBacklogConfigurationLevelModel
	require.False(t, got.TaskBacklog.As(context.Background(), &task, basetypes.ObjectAsOptions{}).HasError())
	assert.True(t, task.Rank.IsNull())
	assert.True(t, task.DefaultWorkItemType.IsNull())
	assert.False(t, task.ColumnFields.IsNull())
	assert.Empty(t, task.ColumnFields.Elements())
}

func TestTeamBacklogConfigurationDataSource_Read_APIErrorIsADiagnostic(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBacklogConfigurations(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF400497: the team has no backlog iteration"))

	resp := teamBacklogConfigurationTestRead(t, mock)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "TF400497")
}

func TestTeamBacklogConfigurationDataSource_Read_EmptyResponseIsADiagnostic(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBacklogConfigurations(gomock.Any(), gomock.Any()).Return(nil, nil)

	resp := teamBacklogConfigurationTestRead(t, mock)
	require.True(t, resp.Diagnostics.HasError())
}
