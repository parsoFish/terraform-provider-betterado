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
	teamBacklogsTestProjectID = "6ddb680c-093d-4953-9561-2266eb7af800"
	teamBacklogsTestTeamID    = "11111111-2222-3333-4444-555555555555"
)

func teamBacklogsTestSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewTeamBacklogsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func teamBacklogsTestRead(t *testing.T, mock *azdosdkmocks.MockWorkClient) *datasource.ReadResponse {
	t.Helper()
	s := teamBacklogsTestSchema(t)
	raw := tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
	st := tfsdk.State{Schema: s, Raw: raw}
	require.False(t, st.SetAttribute(context.Background(), path.Root("project_id"), teamBacklogsTestProjectID).HasError())
	require.False(t, st.SetAttribute(context.Background(), path.Root("team_id"), teamBacklogsTestTeamID).HasError())

	d := &TeamBacklogsDataSource{client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: st.Raw}}, resp)
	return resp
}

func teamBacklogsTestLevels() *[]adowork.BacklogLevelConfiguration {
	portfolio, requirement := adowork.BacklogTypeValues.Portfolio, adowork.BacklogTypeValues.Requirement
	return &[]adowork.BacklogLevelConfiguration{
		{
			Id:                  converter.String("Microsoft.FeatureCategory"),
			Name:                converter.String("Features"),
			Rank:                converter.Int(3),
			Type:                &portfolio,
			Color:               converter.String("FF773B93"),
			IsHidden:            converter.Bool(false),
			WorkItemCountLimit:  converter.Int(1000),
			DefaultWorkItemType: &workitemtracking.WorkItemTypeReference{Name: converter.String("Feature")},
			WorkItemTypes:       &[]workitemtracking.WorkItemTypeReference{{Name: converter.String("Feature")}},
			AddPanelFields: &[]workitemtracking.WorkItemFieldReference{
				{ReferenceName: converter.String("System.Title"), Name: converter.String("Title")},
			},
			ColumnFields: &[]adowork.BacklogColumn{
				{
					ColumnFieldReference: &workitemtracking.WorkItemFieldReference{ReferenceName: converter.String("System.State"), Name: converter.String("State")},
					Width:                converter.Int(100),
				},
			},
		},
		{
			// Only what the service always sends: the rest must come out null or empty.
			Id:   converter.String("Microsoft.RequirementCategory"),
			Name: converter.String("Stories"),
			Type: &requirement,
		},
	}
}

func TestTeamBacklogsDataSource_Schema(t *testing.T) {
	s := teamBacklogsTestSchema(t)
	for _, n := range []string{"project_id", "team_id"} {
		require.Contains(t, s.Attributes, n)
		assert.True(t, s.Attributes[n].IsRequired(), n)
	}
	for _, n := range []string{"id", "backlogs"} {
		require.Contains(t, s.Attributes, n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
		assert.False(t, s.Attributes[n].IsOptional(), n)
	}
}

func TestTeamBacklogsDataSource_Read_FlattensEveryLevel(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBacklogs(gomock.Any(), adowork.GetBacklogsArgs{
		Project: converter.String(teamBacklogsTestProjectID),
		Team:    converter.String(teamBacklogsTestTeamID),
	}).Return(teamBacklogsTestLevels(), nil)

	resp := teamBacklogsTestRead(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got teamBacklogsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, teamBacklogsTestProjectID+"/"+teamBacklogsTestTeamID, got.ID.ValueString())

	var levels []teamBacklogsLevelModel
	require.False(t, got.Backlogs.ElementsAs(context.Background(), &levels, false).HasError())
	require.Len(t, levels, 2)

	features := levels[0]
	assert.Equal(t, "Microsoft.FeatureCategory", features.ID.ValueString())
	assert.Equal(t, "Features", features.Name.ValueString())
	assert.Equal(t, int64(3), features.Rank.ValueInt64())
	assert.Equal(t, "portfolio", features.Type.ValueString())
	assert.Equal(t, "FF773B93", features.Color.ValueString())
	assert.False(t, features.IsHidden.IsNull())
	assert.False(t, features.IsHidden.ValueBool())
	assert.Equal(t, int64(1000), features.WorkItemCountLimit.ValueInt64())

	var def teamBacklogsWorkItemTypeModel
	require.False(t, features.DefaultWorkItemType.As(context.Background(), &def, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "Feature", def.Name.ValueString())

	var panel []teamBacklogsFieldModel
	require.False(t, features.AddPanelFields.ElementsAs(context.Background(), &panel, false).HasError())
	require.Len(t, panel, 1)
	assert.Equal(t, "System.Title", panel[0].ReferenceName.ValueString())

	var cols []teamBacklogsColumnModel
	require.False(t, features.ColumnFields.ElementsAs(context.Background(), &cols, false).HasError())
	require.Len(t, cols, 1)
	assert.Equal(t, "System.State", cols[0].FieldReferenceName.ValueString())
	assert.Equal(t, int64(100), cols[0].Width.ValueInt64())

	stories := levels[1]
	assert.Equal(t, "requirement", stories.Type.ValueString())
	assert.True(t, stories.Rank.IsNull())
	assert.True(t, stories.IsHidden.IsNull())
	assert.True(t, stories.DefaultWorkItemType.IsNull())
	assert.False(t, stories.WorkItemTypes.IsNull())
	assert.Empty(t, stories.WorkItemTypes.Elements())
	assert.Empty(t, stories.ColumnFields.Elements())
}

func TestTeamBacklogsDataSource_Read_NoLevelsIsAnEmptyList(t *testing.T) {
	for name, answer := range map[string]*[]adowork.BacklogLevelConfiguration{
		"nil":   nil,
		"empty": {},
	} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mock := azdosdkmocks.NewMockWorkClient(ctrl)
			mock.EXPECT().GetBacklogs(gomock.Any(), gomock.Any()).Return(answer, nil)

			resp := teamBacklogsTestRead(t, mock)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			var got teamBacklogsModel
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
			assert.False(t, got.Backlogs.IsNull())
			assert.Empty(t, got.Backlogs.Elements())
		})
	}
}

func TestTeamBacklogsDataSource_Read_APIErrorIsADiagnostic(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBacklogs(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF400497: the team has no backlog iteration"))

	resp := teamBacklogsTestRead(t, mock)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "TF400497")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), teamBacklogsTestTeamID)
}
