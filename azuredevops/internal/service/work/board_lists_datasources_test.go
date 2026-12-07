//go:build all || work

package work

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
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
	boardListsTestProject = "11111111-1111-1111-1111-111111111111"
	boardListsTestTeam    = "22222222-2222-2222-2222-222222222222"
)

// boardListsTestRead runs the Read of a data source against a configuration made of the given
// string attributes (every other attribute is null) and returns the response.
func boardListsTestRead(t *testing.T, ds datasource.DataSource, mock *azdosdkmocks.MockWorkClient, config map[string]string) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError())

	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		if value, set := config[name]; set {
			values[name] = tftypes.NewValue(tftypes.String, value)
		} else {
			values[name] = tftypes.NewValue(typ, nil)
		}
	}
	raw := tftypes.NewValue(objType, values)

	configurable, ok := ds.(datasource.DataSourceWithConfigure)
	require.True(t, ok)
	var cfgResp datasource.ConfigureResponse
	configurable.Configure(ctx, datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{WorkClient: mock}}, &cfgResp)
	require.False(t, cfgResp.Diagnostics.HasError(), "%v", cfgResp.Diagnostics)

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw}}, resp)
	return resp
}

// boardListsTestStrings reads one attribute of every element of a list attribute of the state.
func boardListsTestStrings(t *testing.T, resp *datasource.ReadResponse, list, attribute string) []string {
	t.Helper()
	var elems []types.Object
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root(list), &elems).HasError())
	out := make([]string, 0, len(elems))
	for _, e := range elems {
		value, ok := e.Attributes()[attribute].(types.String)
		require.True(t, ok, "attribute %q of %q is not a string", attribute, list)
		if value.IsNull() {
			out = append(out, "<null>")
			continue
		}
		out = append(out, value.ValueString())
	}
	return out
}

func boardListsTestAttr(t *testing.T, resp *datasource.ReadResponse, name string) string {
	t.Helper()
	var value types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root(name), &value).HasError())
	return value.ValueString()
}

func boardListsTestSchemaOf(t *testing.T, ds datasource.DataSource) datasource.SchemaResponse {
	t.Helper()
	var resp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func TestBoardsDataSource_Schema(t *testing.T) {
	s := boardListsTestSchemaOf(t, NewBoardsDataSource()).Schema
	assert.True(t, s.Attributes["project_id"].IsRequired())
	assert.True(t, s.Attributes["team_id"].IsRequired())
	assert.True(t, s.Attributes["boards"].IsComputed())
	assert.True(t, s.Attributes["id"].IsComputed())
}

func TestBoardsDataSource_Read(t *testing.T) {
	storiesID := uuid.MustParse("2ebb6a06-96b8-4a33-bbfa-08ec0c73b775")
	featuresID := uuid.MustParse("cbdc632c-054e-455d-99ba-a90f03b3ec60")
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetBoards(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.GetBoardsArgs) (*[]adowork.BoardReference, error) {
			assert.Equal(t, boardListsTestProject, *args.Project)
			assert.Equal(t, boardListsTestTeam, *args.Team)
			return &[]adowork.BoardReference{
				{Id: &storiesID, Name: converter.String("Stories"), Url: converter.String("https://example.invalid/stories")},
				{Id: &featuresID, Name: converter.String("Features")},
				{Name: converter.String("No id")},
			}, nil
		},
	)

	resp := boardListsTestRead(t, NewBoardsDataSource(), mock, map[string]string{"project_id": boardListsTestProject, "team_id": boardListsTestTeam})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, boardListsTestProject+"/"+boardListsTestTeam, boardListsTestAttr(t, resp, "id"))
	assert.Equal(t, []string{"Stories", "Features", "No id"}, boardListsTestStrings(t, resp, "boards", "name"))
	assert.Equal(t, []string{storiesID.String(), featuresID.String(), "<null>"}, boardListsTestStrings(t, resp, "boards", "id"))
}

func TestBoardsDataSource_Read_Empty(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetBoards(gomock.Any(), gomock.Any()).Return(&[]adowork.BoardReference{}, nil)
	resp := boardListsTestRead(t, NewBoardsDataSource(), mock, map[string]string{"project_id": boardListsTestProject, "team_id": boardListsTestTeam})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, boardListsTestStrings(t, resp, "boards", "name"))
}

func TestBoardsDataSource_Read_ErrorIsReturned(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetBoards(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := boardListsTestRead(t, NewBoardsDataSource(), mock, map[string]string{"project_id": boardListsTestProject, "team_id": boardListsTestTeam})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestBoardChartsDataSource_Schema(t *testing.T) {
	s := boardListsTestSchemaOf(t, NewBoardChartsDataSource()).Schema
	for _, name := range []string{"project_id", "team_id", "board"} {
		assert.True(t, s.Attributes[name].IsRequired(), name)
	}
	assert.True(t, s.Attributes["charts"].IsComputed())
}

func TestBoardChartsDataSource_Read(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetBoardCharts(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.GetBoardChartsArgs) (*[]adowork.BoardChartReference, error) {
			assert.Equal(t, boardListsTestProject, *args.Project)
			assert.Equal(t, boardListsTestTeam, *args.Team)
			assert.Equal(t, "Stories", *args.Board)
			return &[]adowork.BoardChartReference{{Name: converter.String("cumulativeFlow"), Url: converter.String("https://example.invalid/chart")}}, nil
		},
	)

	resp := boardListsTestRead(t, NewBoardChartsDataSource(), mock, map[string]string{"project_id": boardListsTestProject, "team_id": boardListsTestTeam, "board": "Stories"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, boardListsTestProject+"/"+boardListsTestTeam+"/Stories", boardListsTestAttr(t, resp, "id"))
	assert.Equal(t, []string{"cumulativeFlow"}, boardListsTestStrings(t, resp, "charts", "name"))
}

func TestBoardChartsDataSource_Read_ErrorIsReturned(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetBoardCharts(gomock.Any(), gomock.Any()).Return(nil, errors.New("no such board"))
	resp := boardListsTestRead(t, NewBoardChartsDataSource(), mock, map[string]string{"project_id": boardListsTestProject, "team_id": boardListsTestTeam, "board": "Nope"})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no such board")
}

func TestTeamIterationsDataSource_Schema(t *testing.T) {
	s := boardListsTestSchemaOf(t, NewTeamIterationsDataSource()).Schema
	assert.True(t, s.Attributes["project_id"].IsRequired())
	assert.True(t, s.Attributes["team_id"].IsRequired())
	assert.True(t, s.Attributes["timeframe"].IsOptional())
	assert.False(t, s.Attributes["timeframe"].IsComputed())
	assert.True(t, s.Attributes["iterations"].IsComputed())
}

// TestTeamIterationsDataSource_TimeframeValidator holds work-boards-018: the service accepts the
// time frame "current" and nothing else.
func TestTeamIterationsDataSource_TimeframeValidator(t *testing.T) {
	s := boardListsTestSchemaOf(t, NewTeamIterationsDataSource()).Schema
	attribute, ok := s.Attributes["timeframe"].(interface{ StringValidators() []validator.String })
	require.True(t, ok)
	validators := attribute.StringValidators()
	require.NotEmpty(t, validators)

	check := func(value string) bool {
		var resp validator.StringResponse
		for _, v := range validators {
			v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("timeframe"), ConfigValue: types.StringValue(value)}, &resp)
		}
		return !resp.Diagnostics.HasError()
	}
	assert.True(t, check("current"))
	assert.True(t, check("Current"))
	for _, rejected := range []string{"past", "future", "", "all"} {
		assert.False(t, check(rejected), "%q must be rejected", rejected)
	}
}

func TestTeamIterationsDataSource_Read(t *testing.T) {
	currentID := uuid.MustParse("7c6f1ac0-e860-4585-b1d9-7a829799840d")
	datedID := uuid.MustParse("9becb708-c842-4574-8328-408692bd2a88")
	current, future := adowork.TimeFrameValues.Current, adowork.TimeFrameValues.Future
	start := azuredevops.Time{Time: time.Date(2030, 1, 7, 0, 0, 0, 0, time.UTC)}
	finish := azuredevops.Time{Time: time.Date(2030, 1, 20, 0, 0, 0, 0, time.UTC)}
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetTeamIterations(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.GetTeamIterationsArgs) (*[]adowork.TeamSettingsIteration, error) {
			assert.Equal(t, boardListsTestProject, *args.Project)
			assert.Equal(t, boardListsTestTeam, *args.Team)
			assert.Nil(t, args.Timeframe, "no timeframe is sent unless it is configured")
			return &[]adowork.TeamSettingsIteration{
				{Id: &currentID, Name: converter.String("Iteration 1"), Path: converter.String(`P\Iteration 1`), Attributes: &adowork.TeamIterationAttributes{TimeFrame: &current}},
				{Id: &datedID, Name: converter.String("Sprint"), Path: converter.String(`P\Sprint`), Attributes: &adowork.TeamIterationAttributes{StartDate: &start, FinishDate: &finish, TimeFrame: &future}},
				{Name: converter.String("Bare")},
			}, nil
		},
	)

	resp := boardListsTestRead(t, NewTeamIterationsDataSource(), mock, map[string]string{"project_id": boardListsTestProject, "team_id": boardListsTestTeam})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, boardListsTestProject+"/"+boardListsTestTeam, boardListsTestAttr(t, resp, "id"))
	assert.Equal(t, []string{"Iteration 1", "Sprint", "Bare"}, boardListsTestStrings(t, resp, "iterations", "name"))
	assert.Equal(t, []string{currentID.String(), datedID.String(), "<null>"}, boardListsTestStrings(t, resp, "iterations", "id"))
	assert.Equal(t, []string{"<null>", "2030-01-07T00:00:00Z", "<null>"}, boardListsTestStrings(t, resp, "iterations", "start_date"))
	assert.Equal(t, []string{"<null>", "2030-01-20T00:00:00Z", "<null>"}, boardListsTestStrings(t, resp, "iterations", "finish_date"))
	assert.Equal(t, []string{"current", "future", "<null>"}, boardListsTestStrings(t, resp, "iterations", "time_frame"))
	assert.Equal(t, []string{`P\Iteration 1`, `P\Sprint`, "<null>"}, boardListsTestStrings(t, resp, "iterations", "path"))
}

func TestTeamIterationsDataSource_Read_TimeframeIsSent(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetTeamIterations(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.GetTeamIterationsArgs) (*[]adowork.TeamSettingsIteration, error) {
			require.NotNil(t, args.Timeframe)
			assert.Equal(t, "current", *args.Timeframe)
			return &[]adowork.TeamSettingsIteration{}, nil
		},
	)
	resp := boardListsTestRead(t, NewTeamIterationsDataSource(), mock, map[string]string{"project_id": boardListsTestProject, "team_id": boardListsTestTeam, "timeframe": "current"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, boardListsTestStrings(t, resp, "iterations", "id"))
}

func TestTeamIterationsDataSource_Read_ErrorIsReturned(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetTeamIterations(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := boardListsTestRead(t, NewTeamIterationsDataSource(), mock, map[string]string{"project_id": boardListsTestProject, "team_id": boardListsTestTeam})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestBoardRowSuggestedValuesDataSource_Schema(t *testing.T) {
	s := boardListsTestSchemaOf(t, NewBoardRowSuggestedValuesDataSource()).Schema
	assert.True(t, s.Attributes["project_id"].IsOptional())
	assert.True(t, s.Attributes["values"].IsComputed())
	assert.True(t, s.Attributes["id"].IsComputed())
}

func TestBoardRowSuggestedValuesDataSource_Read_Project(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetRowSuggestedValues(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.GetRowSuggestedValuesArgs) (*[]adowork.BoardSuggestedValue, error) {
			require.NotNil(t, args.Project)
			assert.Equal(t, boardListsTestProject, *args.Project)
			return &[]adowork.BoardSuggestedValue{{Name: converter.String("Expedite")}, {Name: converter.String("Standard")}}, nil
		},
	)
	resp := boardListsTestRead(t, NewBoardRowSuggestedValuesDataSource(), mock, map[string]string{"project_id": boardListsTestProject})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, boardListsTestProject, boardListsTestAttr(t, resp, "id"))
	assert.Equal(t, []string{"Expedite", "Standard"}, boardListsTestStrings(t, resp, "values", "name"))
}

func TestBoardRowSuggestedValuesDataSource_Read_OrganizationWhenNoProject(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetRowSuggestedValues(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.GetRowSuggestedValuesArgs) (*[]adowork.BoardSuggestedValue, error) {
			assert.Nil(t, args.Project)
			return &[]adowork.BoardSuggestedValue{}, nil
		},
	)
	resp := boardListsTestRead(t, NewBoardRowSuggestedValuesDataSource(), mock, map[string]string{})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, boardRowSuggestedValuesOrganizationID, boardListsTestAttr(t, resp, "id"))
	assert.Empty(t, boardListsTestStrings(t, resp, "values", "name"))
}

func TestBoardRowSuggestedValuesDataSource_Read_ErrorIsReturned(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetRowSuggestedValues(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := boardListsTestRead(t, NewBoardRowSuggestedValuesDataSource(), mock, map[string]string{"project_id": boardListsTestProject})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestBoardListsConfigure_WrongProviderData(t *testing.T) {
	var resp datasource.ConfigureResponse
	boardListsConfigure(datasource.ConfigureRequest{ProviderData: "not a client"}, &resp, new(*client.AggregatedClient))
	require.True(t, resp.Diagnostics.HasError())
}
