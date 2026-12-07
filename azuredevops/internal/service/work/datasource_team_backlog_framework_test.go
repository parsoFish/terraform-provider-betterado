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
	teamBacklogTestProjectID = "6ddb680c-093d-4953-9561-2266eb7af800"
	teamBacklogTestTeamID    = "11111111-2222-3333-4444-555555555555"
	teamBacklogTestLevelID   = "Microsoft.RequirementCategory"
)

func teamBacklogTestSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewTeamBacklogDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func teamBacklogTestRead(t *testing.T, mock *azdosdkmocks.MockWorkClient, projectID, teamID, backlogID string) *datasource.ReadResponse {
	t.Helper()
	s := teamBacklogTestSchema(t)
	raw := tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
	st := tfsdk.State{Schema: s, Raw: raw}
	require.False(t, st.SetAttribute(context.Background(), path.Root("project_id"), projectID).HasError())
	require.False(t, st.SetAttribute(context.Background(), path.Root("team_id"), teamID).HasError())
	require.False(t, st.SetAttribute(context.Background(), path.Root("backlog_id"), backlogID).HasError())

	d := &TeamBacklogDataSource{client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: st.Raw}}, resp)
	return resp
}

func teamBacklogTestLevel() *adowork.BacklogLevelConfiguration {
	lvl := adowork.BacklogTypeValues.Requirement
	return &adowork.BacklogLevelConfiguration{
		Id:                  converter.String(teamBacklogTestLevelID),
		Name:                converter.String("Stories"),
		Rank:                converter.Int(2),
		Type:                &lvl,
		Color:               converter.String("FF0098C7"),
		IsHidden:            converter.Bool(true),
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
			{
				ColumnFieldReference: &workitemtracking.WorkItemFieldReference{ReferenceName: converter.String("System.Title"), Name: converter.String("Title")},
				Width:                converter.Int(400),
			},
		},
	}
}

func TestTeamBacklogDataSource_Schema(t *testing.T) {
	s := teamBacklogTestSchema(t)
	for _, n := range []string{"project_id", "team_id", "backlog_id"} {
		require.Contains(t, s.Attributes, n)
		assert.True(t, s.Attributes[n].IsRequired(), n)
	}
	for _, n := range []string{
		"id", "name", "rank", "type", "color", "is_hidden", "work_item_count_limit",
		"default_work_item_type", "work_item_types", "add_panel_fields", "column_fields",
	} {
		require.Contains(t, s.Attributes, n, n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
		assert.False(t, s.Attributes[n].IsOptional(), n)
	}
}

func TestTeamBacklogDataSource_Read_FlattensEveryField(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBacklog(gomock.Any(), adowork.GetBacklogArgs{
		Project: converter.String(teamBacklogTestProjectID),
		Team:    converter.String(teamBacklogTestTeamID),
		Id:      converter.String(teamBacklogTestLevelID),
	}).Return(teamBacklogTestLevel(), nil)

	resp := teamBacklogTestRead(t, mock, teamBacklogTestProjectID, teamBacklogTestTeamID, teamBacklogTestLevelID)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got teamBacklogModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, teamBacklogTestLevelID, got.ID.ValueString())
	assert.Equal(t, "Stories", got.Name.ValueString())
	assert.Equal(t, int64(2), got.Rank.ValueInt64())
	assert.Equal(t, "requirement", got.Type.ValueString())
	assert.Equal(t, "FF0098C7", got.Color.ValueString())
	assert.True(t, got.IsHidden.ValueBool())
	assert.Equal(t, int64(1000), got.WorkItemCountLimit.ValueInt64())

	var def teamBacklogWorkItemTypeModel
	require.False(t, got.DefaultWorkItemType.As(context.Background(), &def, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "User Story", def.Name.ValueString())

	var types1 []teamBacklogWorkItemTypeModel
	require.False(t, got.WorkItemTypes.ElementsAs(context.Background(), &types1, false).HasError())
	require.Len(t, types1, 2)
	assert.Equal(t, "Bug", types1[1].Name.ValueString())

	var panel []teamBacklogFieldModel
	require.False(t, got.AddPanelFields.ElementsAs(context.Background(), &panel, false).HasError())
	require.Len(t, panel, 1)
	assert.Equal(t, "System.Title", panel[0].ReferenceName.ValueString())
	assert.Equal(t, "Title", panel[0].Name.ValueString())

	var cols []teamBacklogColumnModel
	require.False(t, got.ColumnFields.ElementsAs(context.Background(), &cols, false).HasError())
	require.Len(t, cols, 2)
	assert.Equal(t, "System.State", cols[0].FieldReferenceName.ValueString())
	assert.Equal(t, "State", cols[0].FieldName.ValueString())
	assert.Equal(t, int64(100), cols[0].Width.ValueInt64())
	assert.Equal(t, int64(400), cols[1].Width.ValueInt64())
}

func TestTeamBacklogDataSource_Read_MissingOptionalPartsAreNullOrEmpty(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBacklog(gomock.Any(), gomock.Any()).Return(&adowork.BacklogLevelConfiguration{
		Id:   converter.String(teamBacklogTestLevelID),
		Name: converter.String("Stories"),
		ColumnFields: &[]adowork.BacklogColumn{
			{Width: converter.Int(50)}, // no field reference
		},
	}, nil)

	resp := teamBacklogTestRead(t, mock, teamBacklogTestProjectID, teamBacklogTestTeamID, teamBacklogTestLevelID)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got teamBacklogModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.Rank.IsNull())
	assert.True(t, got.Type.IsNull())
	assert.True(t, got.IsHidden.IsNull())
	assert.True(t, got.DefaultWorkItemType.IsNull())
	assert.Empty(t, got.WorkItemTypes.Elements())
	assert.False(t, got.WorkItemTypes.IsNull())
	assert.Empty(t, got.AddPanelFields.Elements())

	var cols []teamBacklogColumnModel
	require.False(t, got.ColumnFields.ElementsAs(context.Background(), &cols, false).HasError())
	require.Len(t, cols, 1)
	assert.True(t, cols[0].FieldReferenceName.IsNull())
	assert.Equal(t, int64(50), cols[0].Width.ValueInt64())
}

func TestTeamBacklogDataSource_Read_APIErrorIsADiagnostic(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBacklog(gomock.Any(), gomock.Any()).Return(nil, errors.New("Backlog 'Microsoft.NoSuch' not found."))

	resp := teamBacklogTestRead(t, mock, teamBacklogTestProjectID, teamBacklogTestTeamID, "Microsoft.NoSuch")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Microsoft.NoSuch")
}

func TestTeamBacklogDataSource_Read_EmptyResponseIsADiagnostic(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBacklog(gomock.Any(), gomock.Any()).Return(&adowork.BacklogLevelConfiguration{}, nil)

	resp := teamBacklogTestRead(t, mock, teamBacklogTestProjectID, teamBacklogTestTeamID, teamBacklogTestLevelID)
	require.True(t, resp.Diagnostics.HasError())
}
