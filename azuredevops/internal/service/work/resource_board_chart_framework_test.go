//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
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
	boardChartTestProject = "11111111-1111-1111-1111-111111111111"
	boardChartTestTeam    = "22222222-2222-2222-2222-222222222222"
	boardChartTestBoard   = "Stories"
	boardChartTestName    = "cumulativeFlow"
	boardChartTestStart   = "2026-03-02T00:00:00Z"
)

var boardChartTestFastSettle = boardChartSettleConfig{timeout: 2 * time.Second, interval: time.Millisecond, stableReads: 2}

func boardChartTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewBoardChartResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp.Schema
}

func boardChartTestResource(mock *azdosdkmocks.MockWorkClient) *BoardChartResource {
	return &BoardChartResource{client: &client.AggregatedClient{WorkClient: mock}, settle: boardChartTestFastSettle}
}

func boardChartTestModel(start *string, hideIn, hideOut bool) boardChartModel {
	m := boardChartModel{
		ID:                 types.StringUnknown(),
		ProjectID:          types.StringValue(boardChartTestProject),
		TeamID:             types.StringValue(boardChartTestTeam),
		Board:              types.StringValue(boardChartTestBoard),
		Name:               types.StringValue(boardChartTestName),
		StartDate:          types.StringNull(),
		HideIncomingColumn: types.BoolValue(hideIn),
		HideOutgoingColumn: types.BoolValue(hideOut),
	}
	if start != nil {
		m.StartDate = types.StringValue(*start)
	}
	return m
}

func boardChartTestPlan(t *testing.T, m boardChartModel) tfsdk.Plan {
	t.Helper()
	s := boardChartTestSchema(t)
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan
}

func boardChartTestState(t *testing.T, m boardChartModel) tfsdk.State {
	t.Helper()
	s := boardChartTestSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func boardChartTestEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	s := boardChartTestSchema(t)
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

func boardChartTestAPIChart(start interface{}, hideIn, hideOut bool) *work.BoardChart {
	settings := map[string]interface{}{boardChartKeyStartDate: start, boardChartKeyHideIn: hideIn, boardChartKeyHideOut: hideOut}
	return &work.BoardChart{Name: converter.String(boardChartTestName), Settings: &settings}
}

func boardChartTestHTTPError(status int) error {
	return azuredevops.WrappedError{StatusCode: &status, Message: converter.String(http.StatusText(status))}
}

func boardChartTestRead(t *testing.T, r *BoardChartResource, m boardChartModel) *resource.ReadResponse {
	t.Helper()
	resp := &resource.ReadResponse{State: boardChartTestState(t, m)}
	r.Read(context.Background(), resource.ReadRequest{State: boardChartTestState(t, m)}, resp)
	return resp
}

func boardChartTestStored(start *string, hideIn, hideOut bool) boardChartModel {
	m := boardChartTestModel(start, hideIn, hideOut)
	m.ID = types.StringValue(boardChartResourceID(boardChartTestProject, boardChartTestTeam, boardChartTestBoard, boardChartTestName))
	return m
}

func TestBoardChartResource_SchemaAttributes(t *testing.T) {
	s := boardChartTestSchema(t)
	for _, n := range []string{"project_id", "team_id", "board", "name"} {
		require.Contains(t, s.Attributes, n)
		assert.True(t, s.Attributes[n].IsRequired(), n)
	}
	for _, n := range []string{"hide_incoming_column", "hide_outgoing_column"} {
		assert.True(t, s.Attributes[n].IsOptional() && s.Attributes[n].IsComputed(), n)
	}
	assert.True(t, s.Attributes["start_date"].IsOptional())
	assert.False(t, s.Attributes["start_date"].IsComputed())
	assert.True(t, s.Attributes["id"].IsComputed())
}

func TestBoardChartResource_Create_SendsEveryKeyAndBuildsStateFromTheResponse(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	start := boardChartTestStart
	mock.EXPECT().UpdateBoardChart(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args work.UpdateBoardChartArgs) (*work.BoardChart, error) {
			assert.Equal(t, boardChartTestProject, *args.Project)
			assert.Equal(t, boardChartTestTeam, *args.Team)
			assert.Equal(t, boardChartTestBoard, *args.Board)
			assert.Equal(t, boardChartTestName, *args.Name)
			assert.Equal(t, map[string]interface{}{
				boardChartKeyStartDate: boardChartTestStart, boardChartKeyHideIn: true, boardChartKeyHideOut: false,
			}, *args.Chart.Settings)
			return boardChartTestAPIChart(boardChartTestStart, true, false), nil
		},
	)
	mock.EXPECT().GetBoardChart(gomock.Any(), gomock.Any()).Return(boardChartTestAPIChart(boardChartTestStart, true, false), nil).AnyTimes()

	r := boardChartTestResource(mock)
	resp := &resource.CreateResponse{State: boardChartTestEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: boardChartTestPlan(t, boardChartTestModel(&start, true, false))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got boardChartModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, boardChartTestProject+"/"+boardChartTestTeam+"/Stories/cumulativeFlow", got.ID.ValueString())
	assert.Equal(t, boardChartTestStart, got.StartDate.ValueString())
	assert.True(t, got.HideIncomingColumn.ValueBool())
	assert.False(t, got.HideOutgoingColumn.ValueBool())
}

func TestBoardChartResource_Create_WithoutStartDateSendsNull(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateBoardChart(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args work.UpdateBoardChartArgs) (*work.BoardChart, error) {
			settings := *args.Chart.Settings
			v, present := settings[boardChartKeyStartDate]
			assert.True(t, present, "startDate must be sent so a removed date is cleared")
			assert.Nil(t, v)
			return boardChartTestAPIChart(nil, false, false), nil
		},
	)
	mock.EXPECT().GetBoardChart(gomock.Any(), gomock.Any()).Return(boardChartTestAPIChart(nil, false, false), nil).AnyTimes()
	r := boardChartTestResource(mock)
	resp := &resource.CreateResponse{State: boardChartTestEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: boardChartTestPlan(t, boardChartTestModel(nil, false, false))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got boardChartModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.StartDate.IsNull())
}

// A write whose response and first reads still show the old settings must not become state:
// the resource waits until a read shows what was written.
func TestBoardChartResource_Create_WaitsForAStaleRead(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	start := boardChartTestStart
	mock.EXPECT().UpdateBoardChart(gomock.Any(), gomock.Any()).Return(boardChartTestAPIChart(nil, false, false), nil)
	gets := 0
	mock.EXPECT().GetBoardChart(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ work.GetBoardChartArgs) (*work.BoardChart, error) {
			gets++
			if gets < 3 {
				return boardChartTestAPIChart(nil, false, false), nil
			}
			return boardChartTestAPIChart(boardChartTestStart, true, true), nil
		},
	).AnyTimes()

	r := boardChartTestResource(mock)
	resp := &resource.CreateResponse{State: boardChartTestEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: boardChartTestPlan(t, boardChartTestModel(&start, true, true))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 4, gets)
	var got boardChartModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, boardChartTestStart, got.StartDate.ValueString())
	assert.True(t, got.HideIncomingColumn.ValueBool())
	assert.True(t, got.HideOutgoingColumn.ValueBool())
}

// A write whose own response is right is still not trusted until a read agrees, so the reads
// that follow (the refresh and the plan of the next step) do not see the old settings.
func TestBoardChartResource_Create_WaitsForAReadEvenWhenTheResponseIsRight(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	start := boardChartTestStart
	mock.EXPECT().UpdateBoardChart(gomock.Any(), gomock.Any()).Return(boardChartTestAPIChart(boardChartTestStart, true, false), nil)
	gets := 0
	mock.EXPECT().GetBoardChart(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ work.GetBoardChartArgs) (*work.BoardChart, error) {
			gets++
			if gets < 2 {
				return boardChartTestAPIChart(nil, false, false), nil
			}
			return boardChartTestAPIChart(boardChartTestStart, true, false), nil
		},
	).AnyTimes()

	r := boardChartTestResource(mock)
	resp := &resource.CreateResponse{State: boardChartTestEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: boardChartTestPlan(t, boardChartTestModel(&start, true, false))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 3, gets)
}

// Replicas of the service catch up one at a time: a read that matches can be followed by a stale
// one, so one match is not enough.
func TestBoardChartResource_Create_NeedsReadsInARowToAgree(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	start := boardChartTestStart
	mock.EXPECT().UpdateBoardChart(gomock.Any(), gomock.Any()).Return(boardChartTestAPIChart(boardChartTestStart, true, false), nil)
	fresh, stale := boardChartTestAPIChart(boardChartTestStart, true, false), boardChartTestAPIChart(nil, false, false)
	sequence := []*work.BoardChart{fresh, stale, fresh, fresh}
	gets := 0
	mock.EXPECT().GetBoardChart(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ work.GetBoardChartArgs) (*work.BoardChart, error) {
			defer func() { gets++ }()
			return sequence[min(gets, len(sequence)-1)], nil
		},
	).AnyTimes()

	r := boardChartTestResource(mock)
	resp := &resource.CreateResponse{State: boardChartTestEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: boardChartTestPlan(t, boardChartTestModel(&start, true, false))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 4, gets, "the first match was followed by a stale read, so two more were needed")
}

func TestBoardChartResource_Create_TimesOutWhenReadsStayStale(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	start := boardChartTestStart
	mock.EXPECT().UpdateBoardChart(gomock.Any(), gomock.Any()).Return(boardChartTestAPIChart(nil, false, false), nil)
	mock.EXPECT().GetBoardChart(gomock.Any(), gomock.Any()).Return(boardChartTestAPIChart(nil, false, false), nil).AnyTimes()

	r := boardChartTestResource(mock)
	r.settle = boardChartSettleConfig{timeout: 30 * time.Millisecond, interval: time.Millisecond}
	resp := &resource.CreateResponse{State: boardChartTestEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: boardChartTestPlan(t, boardChartTestModel(&start, false, false))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestBoardChartResource_Create_StopsWhenTheContextEnds(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	start := boardChartTestStart
	mock.EXPECT().UpdateBoardChart(gomock.Any(), gomock.Any()).Return(boardChartTestAPIChart(nil, false, false), nil)
	mock.EXPECT().GetBoardChart(gomock.Any(), gomock.Any()).Return(boardChartTestAPIChart(nil, false, false), nil).AnyTimes()

	r := boardChartTestResource(mock)
	r.settle = boardChartSettleConfig{timeout: time.Minute, interval: time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	resp := &resource.CreateResponse{State: boardChartTestEmptyState(t)}
	r.Create(ctx, resource.CreateRequest{Plan: boardChartTestPlan(t, boardChartTestModel(&start, false, false))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "stopped while waiting")
}

func TestBoardChartResource_Create_ReturnsTheWriteError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateBoardChart(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	r := boardChartTestResource(mock)
	resp := &resource.CreateResponse{State: boardChartTestEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: boardChartTestPlan(t, boardChartTestModel(nil, false, false))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestBoardChartResource_Create_RejectsAMalformedStartDate(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	bad := "next monday"
	r := boardChartTestResource(mock)
	resp := &resource.CreateResponse{State: boardChartTestEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: boardChartTestPlan(t, boardChartTestModel(&bad, false, false))}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestBoardChartResource_Read_FlattensTheSettings(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoardChart(gomock.Any(), gomock.Any()).Return(boardChartTestAPIChart("2026-03-02T10:00:00+10:00", false, true), nil)
	resp := boardChartTestRead(t, boardChartTestResource(mock), boardChartTestStored(nil, false, false))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got boardChartModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "2026-03-02T00:00:00Z", got.StartDate.ValueString(), "the date is reported in UTC")
	assert.False(t, got.HideIncomingColumn.ValueBool())
	assert.True(t, got.HideOutgoingColumn.ValueBool())
}

func TestBoardChartResource_Read_NullStartDate(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	start := boardChartTestStart
	mock.EXPECT().GetBoardChart(gomock.Any(), gomock.Any()).Return(boardChartTestAPIChart(nil, false, false), nil)
	resp := boardChartTestRead(t, boardChartTestResource(mock), boardChartTestStored(&start, false, false))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got boardChartModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.StartDate.IsNull(), "a date cleared outside Terraform is drift")
}

func TestBoardChartResource_Read_NotFoundRemovesTheResource(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoardChart(gomock.Any(), gomock.Any()).Return(nil, boardChartTestHTTPError(http.StatusNotFound))
	resp := boardChartTestRead(t, boardChartTestResource(mock), boardChartTestStored(nil, false, false))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means the chart is gone")
}

func TestBoardChartResource_Read_OtherErrorsAreReturned(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, http.StatusForbidden, http.StatusUnauthorized} {
		ctrl := gomock.NewController(t)
		mock := azdosdkmocks.NewMockWorkClient(ctrl)
		mock.EXPECT().GetBoardChart(gomock.Any(), gomock.Any()).Return(nil, boardChartTestHTTPError(status))
		resp := boardChartTestRead(t, boardChartTestResource(mock), boardChartTestStored(nil, false, false))
		require.True(t, resp.Diagnostics.HasError(), "status %d", status)
		assert.False(t, resp.State.Raw.IsNull(), "status %d must not drop the resource", status)
	}
}

func TestBoardChartResource_Update_ClearsTheStartDate(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateBoardChart(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args work.UpdateBoardChartArgs) (*work.BoardChart, error) {
			assert.Nil(t, (*args.Chart.Settings)[boardChartKeyStartDate])
			assert.Equal(t, false, (*args.Chart.Settings)[boardChartKeyHideOut])
			return boardChartTestAPIChart(nil, true, false), nil
		},
	)
	mock.EXPECT().GetBoardChart(gomock.Any(), gomock.Any()).Return(boardChartTestAPIChart(nil, true, false), nil).AnyTimes()
	r := boardChartTestResource(mock)
	resp := &resource.UpdateResponse{State: boardChartTestState(t, boardChartTestStored(nil, false, false))}
	plan := boardChartTestModel(nil, true, false)
	plan.ID = types.StringValue(boardChartResourceID(boardChartTestProject, boardChartTestTeam, boardChartTestBoard, boardChartTestName))
	r.Update(context.Background(), resource.UpdateRequest{Plan: boardChartTestPlan(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got boardChartModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.StartDate.IsNull())
	assert.True(t, got.HideIncomingColumn.ValueBool())
}

func TestBoardChartResource_Delete_PutsTheDefaultsBack(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().UpdateBoardChart(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args work.UpdateBoardChartArgs) (*work.BoardChart, error) {
			assert.Equal(t, map[string]interface{}{
				boardChartKeyStartDate: nil, boardChartKeyHideIn: false, boardChartKeyHideOut: false,
			}, *args.Chart.Settings)
			return boardChartTestAPIChart(nil, false, false), nil
		},
	)
	start := boardChartTestStart
	resp := &resource.DeleteResponse{}
	boardChartTestResource(mock).Delete(context.Background(),
		resource.DeleteRequest{State: boardChartTestState(t, boardChartTestStored(&start, true, true))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestBoardChartResource_Delete_NotFoundIsFine_OtherErrorsAreNot(t *testing.T) {
	for status, wantErr := range map[int]bool{http.StatusNotFound: false, http.StatusInternalServerError: true} {
		ctrl := gomock.NewController(t)
		mock := azdosdkmocks.NewMockWorkClient(ctrl)
		mock.EXPECT().UpdateBoardChart(gomock.Any(), gomock.Any()).Return(nil, boardChartTestHTTPError(status))
		resp := &resource.DeleteResponse{}
		boardChartTestResource(mock).Delete(context.Background(),
			resource.DeleteRequest{State: boardChartTestState(t, boardChartTestStored(nil, false, false))}, resp)
		assert.Equal(t, wantErr, resp.Diagnostics.HasError(), "status %d", status)
	}
}

func TestBoardChartResource_ImportState(t *testing.T) {
	r := boardChartTestResource(nil)
	resp := &resource.ImportStateResponse{State: boardChartTestEmptyState(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: boardChartTestProject + "/" + boardChartTestTeam + "/Stories/cumulativeFlow"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got boardChartModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, boardChartTestProject, got.ProjectID.ValueString())
	assert.Equal(t, boardChartTestTeam, got.TeamID.ValueString())
	assert.Equal(t, "Stories", got.Board.ValueString())
	assert.Equal(t, "cumulativeFlow", got.Name.ValueString())

	for _, bad := range []string{"", "a/b", "x/y/z/w", boardChartTestProject + "/" + boardChartTestTeam + "//cumulativeFlow", boardChartTestProject + "/" + boardChartTestTeam + "/Stories/cumulativeFlow/extra"} {
		resp := &resource.ImportStateResponse{State: boardChartTestEmptyState(t)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q must be refused", bad)
	}
}

func TestBoardChartTimestampValidator(t *testing.T) {
	accepted := []string{"2026-03-02T00:00:00Z", "2026-12-31T23:59:59Z"}
	rejected := []string{"", "2026-03-02", "2026-03-02T00:00:00+10:00", "2026-03-02T00:00:00.5Z", "tomorrow", "2026-13-02T00:00:00Z"}
	for _, v := range accepted {
		resp := &validator.StringResponse{}
		boardChartTimestampValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(v)}, resp)
		assert.False(t, resp.Diagnostics.HasError(), "%q must be accepted", v)
	}
	for _, v := range rejected {
		resp := &validator.StringResponse{}
		boardChartTimestampValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(v)}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "%q must be rejected", v)
	}
	resp := &validator.StringResponse{}
	boardChartTimestampValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringNull()}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "null is left to Required/Optional")
}

func TestBoardChartSettingsFromAPI_RejectsUnexpectedShapes(t *testing.T) {
	_, err := boardChartSettingsFromAPI(nil)
	assert.Error(t, err)
	_, err = boardChartSettingsFromAPI(&work.BoardChart{})
	assert.Error(t, err)
	_, err = boardChartSettingsFromAPI(boardChartTestAPIChart(42, false, false))
	assert.Error(t, err)
	_, err = boardChartSettingsFromAPI(boardChartTestAPIChart("not a date", false, false))
	assert.Error(t, err)
	bad := map[string]interface{}{boardChartKeyHideIn: "yes"}
	_, err = boardChartSettingsFromAPI(&work.BoardChart{Settings: &bad})
	assert.Error(t, err)
}
