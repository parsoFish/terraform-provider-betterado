//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	teamIterationDaysOffTestProject   = "11111111-1111-1111-1111-111111111111"
	teamIterationDaysOffTestTeam      = "22222222-2222-2222-2222-222222222222"
	teamIterationDaysOffTestIteration = "33333333-3333-3333-3333-333333333333"
)

type teamIterationDaysOffTestRange struct{ start, end string }

var (
	teamIterationDaysOffTestChristmas = teamIterationDaysOffTestRange{"2026-12-24T00:00:00Z", "2026-12-26T00:00:00Z"}
	teamIterationDaysOffTestNewYear   = teamIterationDaysOffTestRange{"2027-01-01T00:00:00Z", "2027-01-01T00:00:00Z"}
	teamIterationDaysOffTestFast      = boardChartSettleConfig{timeout: 2 * time.Second, interval: time.Millisecond, stableReads: 2}
)

func teamIterationDaysOffTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewTeamIterationDaysOffResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp.Schema
}

func teamIterationDaysOffTestResource(mock *azdosdkmocks.MockWorkClient) *TeamIterationDaysOffResource {
	return &TeamIterationDaysOffResource{client: &client.AggregatedClient{WorkClient: mock}, settle: teamIterationDaysOffTestFast}
}

func teamIterationDaysOffTestSet(t *testing.T, ranges ...teamIterationDaysOffTestRange) types.Set {
	t.Helper()
	parsed := make([]teamIterationDaysOffRange, 0, len(ranges))
	for _, r := range ranges {
		s, err := boardChartUTCTimestamp(r.start)
		require.NoError(t, err)
		e, err := boardChartUTCTimestamp(r.end)
		require.NoError(t, err)
		parsed = append(parsed, teamIterationDaysOffRange{Start: s, End: e})
	}
	set, diags := teamIterationDaysOffToSet(parsed)
	require.False(t, diags.HasError())
	return set
}

func teamIterationDaysOffTestModel(t *testing.T, id types.String, ranges ...teamIterationDaysOffTestRange) teamIterationDaysOffModel {
	t.Helper()
	return teamIterationDaysOffModel{
		ID: id, ProjectID: types.StringValue(teamIterationDaysOffTestProject), TeamID: types.StringValue(teamIterationDaysOffTestTeam),
		IterationID: types.StringValue(teamIterationDaysOffTestIteration), DaysOff: teamIterationDaysOffTestSet(t, ranges...),
	}
}

func teamIterationDaysOffTestStoredID() types.String {
	return types.StringValue(teamIterationDaysOffResourceID(teamIterationDaysOffTestProject, teamIterationDaysOffTestTeam, teamIterationDaysOffTestIteration))
}

func teamIterationDaysOffTestEmpty(t *testing.T) tfsdk.State {
	t.Helper()
	s := teamIterationDaysOffTestSchema(t)
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

func teamIterationDaysOffTestPlan(t *testing.T, m teamIterationDaysOffModel) tfsdk.Plan {
	t.Helper()
	empty := teamIterationDaysOffTestEmpty(t)
	plan := tfsdk.Plan{Schema: empty.Schema, Raw: empty.Raw}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan
}

func teamIterationDaysOffTestState(t *testing.T, m teamIterationDaysOffModel) tfsdk.State {
	t.Helper()
	st := teamIterationDaysOffTestEmpty(t)
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func teamIterationDaysOffTestAPI(t *testing.T, ranges ...teamIterationDaysOffTestRange) *work.TeamSettingsDaysOff {
	t.Helper()
	list := make([]work.DateRange, 0, len(ranges))
	for _, r := range ranges {
		s, err := time.Parse(time.RFC3339, r.start)
		require.NoError(t, err)
		e, err := time.Parse(time.RFC3339, r.end)
		require.NoError(t, err)
		list = append(list, work.DateRange{Start: &azuredevops.Time{Time: s}, End: &azuredevops.Time{Time: e}})
	}
	return &work.TeamSettingsDaysOff{DaysOff: &list}
}

func teamIterationDaysOffTestHTTPError(status int) error {
	return azuredevops.WrappedError{StatusCode: &status, Message: converter.String(http.StatusText(status))}
}

func teamIterationDaysOffTestRanges(t *testing.T, state tfsdk.State) []teamIterationDaysOffTestRange {
	t.Helper()
	var got teamIterationDaysOffModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	var rows []teamIterationDaysOffRangeModel
	require.False(t, got.DaysOff.ElementsAs(context.Background(), &rows, false).HasError())
	out := make([]teamIterationDaysOffTestRange, 0, len(rows))
	for _, r := range rows {
		out = append(out, teamIterationDaysOffTestRange{r.Start.ValueString(), r.End.ValueString()})
	}
	return out
}

func TestTeamIterationDaysOffResource_Schema(t *testing.T) {
	s := teamIterationDaysOffTestSchema(t)
	for _, n := range []string{"project_id", "team_id", "iteration_id", "days_off"} {
		require.Contains(t, s.Attributes, n)
		assert.True(t, s.Attributes[n].IsRequired(), n)
	}
	assert.True(t, s.Attributes["id"].IsComputed())
}

func TestTeamIterationDaysOffResource_Create_SendsTheWholeListSortedAndBuildsStateFromTheResponse(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTeamDaysOff(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args work.UpdateTeamDaysOffArgs) (*work.TeamSettingsDaysOff, error) {
			assert.Equal(t, teamIterationDaysOffTestProject, *args.Project)
			assert.Equal(t, teamIterationDaysOffTestTeam, *args.Team)
			assert.Equal(t, teamIterationDaysOffTestIteration, args.IterationId.String())
			require.Len(t, *args.DaysOffPatch.DaysOff, 2)
			first := (*args.DaysOffPatch.DaysOff)[0]
			assert.Equal(t, "2026-12-24T00:00:00Z", first.Start.Time.UTC().Format(time.RFC3339))
			assert.Equal(t, "2026-12-26T00:00:00Z", first.End.Time.UTC().Format(time.RFC3339))
			return teamIterationDaysOffTestAPI(t, teamIterationDaysOffTestChristmas, teamIterationDaysOffTestNewYear), nil
		},
	)
	mock.EXPECT().GetTeamDaysOff(gomock.Any(), gomock.Any()).Return(
		teamIterationDaysOffTestAPI(t, teamIterationDaysOffTestChristmas, teamIterationDaysOffTestNewYear), nil,
	).AnyTimes()
	r := teamIterationDaysOffTestResource(mock)
	resp := &resource.CreateResponse{State: teamIterationDaysOffTestEmpty(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: teamIterationDaysOffTestPlan(t,
		teamIterationDaysOffTestModel(t, types.StringUnknown(), teamIterationDaysOffTestNewYear, teamIterationDaysOffTestChristmas))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.ElementsMatch(t, []teamIterationDaysOffTestRange{teamIterationDaysOffTestChristmas, teamIterationDaysOffTestNewYear},
		teamIterationDaysOffTestRanges(t, resp.State))
	var got teamIterationDaysOffModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, teamIterationDaysOffTestProject+"/"+teamIterationDaysOffTestTeam+"/"+teamIterationDaysOffTestIteration, got.ID.ValueString())
}

func TestTeamIterationDaysOffResource_Create_WaitsForAStaleRead(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTeamDaysOff(gomock.Any(), gomock.Any()).Return(teamIterationDaysOffTestAPI(t), nil)
	gets := 0
	mock.EXPECT().GetTeamDaysOff(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ work.GetTeamDaysOffArgs) (*work.TeamSettingsDaysOff, error) {
			gets++
			if gets < 3 {
				return teamIterationDaysOffTestAPI(t), nil
			}
			return teamIterationDaysOffTestAPI(t, teamIterationDaysOffTestChristmas), nil
		},
	).AnyTimes()
	r := teamIterationDaysOffTestResource(mock)
	resp := &resource.CreateResponse{State: teamIterationDaysOffTestEmpty(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: teamIterationDaysOffTestPlan(t,
		teamIterationDaysOffTestModel(t, types.StringUnknown(), teamIterationDaysOffTestChristmas))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 4, gets)
	assert.Equal(t, []teamIterationDaysOffTestRange{teamIterationDaysOffTestChristmas}, teamIterationDaysOffTestRanges(t, resp.State))
}

// A write whose own response is right is still not trusted until a read agrees.
func TestTeamIterationDaysOffResource_Create_WaitsForAReadEvenWhenTheResponseIsRight(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTeamDaysOff(gomock.Any(), gomock.Any()).Return(teamIterationDaysOffTestAPI(t, teamIterationDaysOffTestChristmas), nil)
	gets := 0
	mock.EXPECT().GetTeamDaysOff(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ work.GetTeamDaysOffArgs) (*work.TeamSettingsDaysOff, error) {
			gets++
			if gets < 2 {
				return teamIterationDaysOffTestAPI(t), nil
			}
			return teamIterationDaysOffTestAPI(t, teamIterationDaysOffTestChristmas), nil
		},
	).AnyTimes()
	r := teamIterationDaysOffTestResource(mock)
	resp := &resource.CreateResponse{State: teamIterationDaysOffTestEmpty(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: teamIterationDaysOffTestPlan(t,
		teamIterationDaysOffTestModel(t, types.StringUnknown(), teamIterationDaysOffTestChristmas))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 3, gets)
}

func TestTeamIterationDaysOffResource_Create_TimesOutWhenReadsStayStale(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTeamDaysOff(gomock.Any(), gomock.Any()).Return(teamIterationDaysOffTestAPI(t), nil)
	mock.EXPECT().GetTeamDaysOff(gomock.Any(), gomock.Any()).Return(teamIterationDaysOffTestAPI(t), nil).AnyTimes()
	r := teamIterationDaysOffTestResource(mock)
	r.settle = boardChartSettleConfig{timeout: 30 * time.Millisecond, interval: time.Millisecond}
	resp := &resource.CreateResponse{State: teamIterationDaysOffTestEmpty(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: teamIterationDaysOffTestPlan(t,
		teamIterationDaysOffTestModel(t, types.StringUnknown(), teamIterationDaysOffTestChristmas))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestTeamIterationDaysOffResource_Create_ReturnsTheWriteError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTeamDaysOff(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	r := teamIterationDaysOffTestResource(mock)
	resp := &resource.CreateResponse{State: teamIterationDaysOffTestEmpty(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: teamIterationDaysOffTestPlan(t,
		teamIterationDaysOffTestModel(t, types.StringUnknown(), teamIterationDaysOffTestChristmas))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestTeamIterationDaysOffResource_Update_EmptySetSendsAnEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTeamDaysOff(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args work.UpdateTeamDaysOffArgs) (*work.TeamSettingsDaysOff, error) {
			require.NotNil(t, args.DaysOffPatch.DaysOff, "an empty list is sent, so the days off are cleared")
			assert.Empty(t, *args.DaysOffPatch.DaysOff)
			return teamIterationDaysOffTestAPI(t), nil
		},
	)
	mock.EXPECT().GetTeamDaysOff(gomock.Any(), gomock.Any()).Return(teamIterationDaysOffTestAPI(t), nil).AnyTimes()
	r := teamIterationDaysOffTestResource(mock)
	resp := &resource.UpdateResponse{State: teamIterationDaysOffTestState(t, teamIterationDaysOffTestModel(t, teamIterationDaysOffTestStoredID(), teamIterationDaysOffTestChristmas))}
	r.Update(context.Background(), resource.UpdateRequest{Plan: teamIterationDaysOffTestPlan(t,
		teamIterationDaysOffTestModel(t, teamIterationDaysOffTestStoredID()))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, teamIterationDaysOffTestRanges(t, resp.State))
}

func TestTeamIterationDaysOffResource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetTeamDaysOff(gomock.Any(), gomock.Any()).Return(
		teamIterationDaysOffTestAPI(t, teamIterationDaysOffTestNewYear, teamIterationDaysOffTestChristmas), nil,
	)
	r := teamIterationDaysOffTestResource(mock)
	prior := teamIterationDaysOffTestModel(t, teamIterationDaysOffTestStoredID())
	resp := &resource.ReadResponse{State: teamIterationDaysOffTestState(t, prior)}
	r.Read(context.Background(), resource.ReadRequest{State: teamIterationDaysOffTestState(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.ElementsMatch(t, []teamIterationDaysOffTestRange{teamIterationDaysOffTestChristmas, teamIterationDaysOffTestNewYear},
		teamIterationDaysOffTestRanges(t, resp.State), "days off added outside Terraform are drift")
}

func TestTeamIterationDaysOffResource_Read_NotFoundRemoves_OtherErrorsAreReturned(t *testing.T) {
	for status, gone := range map[int]bool{http.StatusNotFound: true, http.StatusInternalServerError: false, http.StatusForbidden: false} {
		ctrl := gomock.NewController(t)
		mock := azdosdkmocks.NewMockWorkClient(ctrl)
		mock.EXPECT().GetTeamDaysOff(gomock.Any(), gomock.Any()).Return(nil, teamIterationDaysOffTestHTTPError(status))
		prior := teamIterationDaysOffTestModel(t, teamIterationDaysOffTestStoredID(), teamIterationDaysOffTestChristmas)
		resp := &resource.ReadResponse{State: teamIterationDaysOffTestState(t, prior)}
		teamIterationDaysOffTestResource(mock).Read(context.Background(), resource.ReadRequest{State: teamIterationDaysOffTestState(t, prior)}, resp)
		assert.Equal(t, gone, resp.State.Raw.IsNull(), "status %d", status)
		assert.Equal(t, !gone, resp.Diagnostics.HasError(), "status %d", status)
	}
}

func TestTeamIterationDaysOffResource_Delete_ClearsTheList(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateTeamDaysOff(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args work.UpdateTeamDaysOffArgs) (*work.TeamSettingsDaysOff, error) {
			require.NotNil(t, args.DaysOffPatch.DaysOff)
			assert.Empty(t, *args.DaysOffPatch.DaysOff)
			return teamIterationDaysOffTestAPI(t), nil
		},
	)
	resp := &resource.DeleteResponse{}
	teamIterationDaysOffTestResource(mock).Delete(context.Background(), resource.DeleteRequest{
		State: teamIterationDaysOffTestState(t, teamIterationDaysOffTestModel(t, teamIterationDaysOffTestStoredID(), teamIterationDaysOffTestChristmas)),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestTeamIterationDaysOffResource_Delete_NotFoundIsFine_OtherErrorsAreNot(t *testing.T) {
	for status, wantErr := range map[int]bool{http.StatusNotFound: false, http.StatusInternalServerError: true} {
		ctrl := gomock.NewController(t)
		mock := azdosdkmocks.NewMockWorkClient(ctrl)
		mock.EXPECT().UpdateTeamDaysOff(gomock.Any(), gomock.Any()).Return(nil, teamIterationDaysOffTestHTTPError(status))
		resp := &resource.DeleteResponse{}
		teamIterationDaysOffTestResource(mock).Delete(context.Background(), resource.DeleteRequest{
			State: teamIterationDaysOffTestState(t, teamIterationDaysOffTestModel(t, teamIterationDaysOffTestStoredID(), teamIterationDaysOffTestChristmas)),
		}, resp)
		assert.Equal(t, wantErr, resp.Diagnostics.HasError(), "status %d", status)
	}
}

func TestTeamIterationDaysOffResource_ImportState(t *testing.T) {
	r := teamIterationDaysOffTestResource(nil)
	resp := &resource.ImportStateResponse{State: teamIterationDaysOffTestEmpty(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: teamIterationDaysOffTestProject + "/" + teamIterationDaysOffTestTeam + "/" + teamIterationDaysOffTestIteration}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got teamIterationDaysOffModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, teamIterationDaysOffTestIteration, got.IterationID.ValueString())

	for _, bad := range []string{"", "a/b/c", teamIterationDaysOffTestProject + "/" + teamIterationDaysOffTestTeam, teamIterationDaysOffTestProject + "/" + teamIterationDaysOffTestTeam + "/" + teamIterationDaysOffTestIteration + "/x"} {
		resp := &resource.ImportStateResponse{State: teamIterationDaysOffTestEmpty(t)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q must be refused", bad)
	}
}

func TestTeamIterationDaysOffResource_ValidateConfig(t *testing.T) {
	r := teamIterationDaysOffTestResource(nil)
	validate := func(ranges ...teamIterationDaysOffTestRange) *resource.ValidateConfigResponse {
		m := teamIterationDaysOffTestModel(t, types.StringNull(), ranges...)
		st := teamIterationDaysOffTestState(t, m)
		resp := &resource.ValidateConfigResponse{}
		r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: st.Schema, Raw: st.Raw}}, resp)
		return resp
	}
	assert.False(t, validate(teamIterationDaysOffTestChristmas, teamIterationDaysOffTestNewYear).Diagnostics.HasError())
	assert.False(t, validate().Diagnostics.HasError(), "an empty list is valid")
	assert.True(t, validate(teamIterationDaysOffTestRange{"2026-12-26T00:00:00Z", "2026-12-24T00:00:00Z"}).Diagnostics.HasError(), "end before start")
}

func TestTeamIterationDaysOffFromAPI_RejectsAnIncompleteResponse(t *testing.T) {
	_, err := teamIterationDaysOffFromAPI(nil)
	assert.Error(t, err)
	_, err = teamIterationDaysOffFromAPI(&work.TeamSettingsDaysOff{})
	assert.Error(t, err)
	list := []work.DateRange{{Start: &azuredevops.Time{Time: time.Now()}}}
	_, err = teamIterationDaysOffFromAPI(&work.TeamSettingsDaysOff{DaysOff: &list})
	assert.Error(t, err)
}

func teamIterationDaysOffTestDataSourceSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewTeamIterationDaysOffDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp.Schema
}

func teamIterationDaysOffTestDataSourceRead(t *testing.T, mock *azdosdkmocks.MockWorkClient) *datasource.ReadResponse {
	t.Helper()
	s := teamIterationDaysOffTestDataSourceSchema(t)
	raw := tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
	cfgModel := teamIterationDaysOffModel{
		ID: types.StringNull(), ProjectID: types.StringValue(teamIterationDaysOffTestProject), TeamID: types.StringValue(teamIterationDaysOffTestTeam),
		IterationID: types.StringValue(teamIterationDaysOffTestIteration),
		DaysOff:     types.SetNull(types.ObjectType{AttrTypes: teamIterationDaysOffRangeAttrTypes}),
	}
	st := tfsdk.State{Schema: s, Raw: raw}
	require.False(t, st.Set(context.Background(), &cfgModel).HasError())
	d := &TeamIterationDaysOffDataSource{client: &client.AggregatedClient{WorkClient: mock}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: st.Raw}}, resp)
	return resp
}

func TestTeamIterationDaysOffDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetTeamDaysOff(gomock.Any(), gomock.Any()).Return(teamIterationDaysOffTestAPI(t, teamIterationDaysOffTestChristmas), nil)
	resp := teamIterationDaysOffTestDataSourceRead(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []teamIterationDaysOffTestRange{teamIterationDaysOffTestChristmas}, teamIterationDaysOffTestRanges(t, tfsdk.State{Schema: resp.State.Schema, Raw: resp.State.Raw}))
}

func TestTeamIterationDaysOffDataSource_Read_ErrorIsReturned(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetTeamDaysOff(gomock.Any(), gomock.Any()).Return(nil, teamIterationDaysOffTestHTTPError(http.StatusNotFound))
	assert.True(t, teamIterationDaysOffTestDataSourceRead(t, mock).Diagnostics.HasError())
}
