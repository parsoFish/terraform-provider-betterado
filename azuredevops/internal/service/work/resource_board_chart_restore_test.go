//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// boardChartTestService is the service: one chart whose settings a PATCH replaces.
type boardChartTestService struct {
	mu       sync.Mutex
	start    interface{}
	hideIn   bool
	hideOut  bool
	patches  []map[string]interface{}
	patchErr error
	stale    bool // reads keep showing the settings the chart had before the last write
	before   *work.BoardChart
}

func (s *boardChartTestService) chart() *work.BoardChart {
	return boardChartTestAPIChart(s.start, s.hideIn, s.hideOut)
}

func boardChartTestWire(t *testing.T, svc *boardChartTestService) *BoardChartResource {
	t.Helper()
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetBoardChart(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, work.GetBoardChartArgs) (*work.BoardChart, error) {
			svc.mu.Lock()
			defer svc.mu.Unlock()
			if svc.stale && svc.before != nil {
				return svc.before, nil
			}
			return svc.chart(), nil
		},
	).AnyTimes()
	mock.EXPECT().UpdateBoardChart(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args work.UpdateBoardChartArgs) (*work.BoardChart, error) {
			svc.mu.Lock()
			defer svc.mu.Unlock()
			if svc.patchErr != nil {
				return nil, svc.patchErr
			}
			svc.before = svc.chart()
			settings := *args.Chart.Settings
			svc.patches = append(svc.patches, settings)
			svc.start = settings[boardChartKeyStartDate]
			svc.hideIn, _ = settings[boardChartKeyHideIn].(bool)
			svc.hideOut, _ = settings[boardChartKeyHideOut].(bool)
			return svc.chart(), nil
		},
	).AnyTimes()
	return boardChartTestResource(mock)
}

func boardChartTestHarness(t *testing.T, r *BoardChartResource) *workAdoptionHarness {
	t.Helper()
	return newWorkAdoptionHarness(t, "betterado_board_chart", r.client, func() resource.Resource { return r })
}

func TestBoardChartResource_Delete_PutsTheRecordedSettingsBackAndReadsThemBack(t *testing.T) {
	const priorStart = "2026-01-05T00:00:00Z"
	svc := &boardChartTestService{start: priorStart, hideIn: true, hideOut: false}
	r := boardChartTestWire(t, svc)
	h := boardChartTestHarness(t, r)

	start := boardChartTestStart
	state, private, diags := h.create(context.Background(), boardChartTestPlan(t, boardChartTestModel(&start, false, true)).Raw)
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, boardChartTestStart, svc.start)

	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, priorStart, svc.start, "the start date the chart had is back, not the default")
	assert.True(t, svc.hideIn)
	assert.False(t, svc.hideOut)
}

func TestBoardChartResource_Delete_RecordedDefaultsAreWrittenBackToo(t *testing.T) {
	svc := &boardChartTestService{}
	r := boardChartTestWire(t, svc)
	h := boardChartTestHarness(t, r)
	start := boardChartTestStart
	state, private, diags := h.create(context.Background(), boardChartTestPlan(t, boardChartTestModel(&start, true, true)).Raw)
	require.False(t, diags.HasError(), "%v", diags)

	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Nil(t, svc.start)
	assert.False(t, svc.hideIn)
	assert.False(t, svc.hideOut)
}

func TestBoardChartResource_Delete_ReturnsTheAPIMessageWhenTheRestoreIsRefused(t *testing.T) {
	svc := &boardChartTestService{hideIn: true}
	r := boardChartTestWire(t, svc)
	h := boardChartTestHarness(t, r)
	state, private, diags := h.create(context.Background(), boardChartTestPlan(t, boardChartTestModel(nil, false, false)).Raw)
	require.False(t, diags.HasError(), "%v", diags)

	svc.mu.Lock()
	svc.patchErr = errors.New("VS403: the chart cannot be changed")
	svc.mu.Unlock()
	diags = h.destroy(context.Background(), state, private)
	require.True(t, diags.HasError())
	assert.Contains(t, diags[0].Summary()+diags[0].Detail(), "VS403: the chart cannot be changed")
	assert.Contains(t, diags[0].Summary()+diags[0].Detail(), "board chart")
}

func TestBoardChartResource_Delete_ChartGoneIsNotAnError(t *testing.T) {
	svc := &boardChartTestService{}
	r := boardChartTestWire(t, svc)
	h := boardChartTestHarness(t, r)
	state, private, diags := h.create(context.Background(), boardChartTestPlan(t, boardChartTestModel(nil, true, false)).Raw)
	require.False(t, diags.HasError(), "%v", diags)

	svc.mu.Lock()
	svc.patchErr = boardChartTestHTTPError(http.StatusNotFound)
	svc.mu.Unlock()
	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
}

func TestBoardChartResource_Delete_ImportedResourceLeavesTheChart(t *testing.T) {
	svc := &boardChartTestService{start: boardChartTestStart, hideIn: true}
	r := boardChartTestWire(t, svc)
	h := boardChartTestHarness(t, r)
	st := boardChartTestState(t, boardChartTestStored(nil, true, false))

	diags := h.destroy(context.Background(), st.Raw, nil)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Empty(t, svc.patches, "an imported resource has no record: nothing is written")
	assert.Equal(t, boardChartTestStart, svc.start)
}

// The write is accepted but the reads never show it: Create fails, yet the
// resource is tracked and the record of the prior settings survives.
func TestBoardChartResource_Create_KeepsStateAndRecordWhenTheSettleFails(t *testing.T) {
	const priorStart = "2026-01-05T00:00:00Z"
	svc := &boardChartTestService{start: priorStart, hideOut: true, stale: true}
	r := boardChartTestWire(t, svc)
	h := boardChartTestHarness(t, r)
	start := boardChartTestStart

	state, private, diags := h.create(context.Background(), boardChartTestPlan(t, boardChartTestModel(&start, true, false)).Raw)
	require.True(t, diags.HasError(), "the settle must fail")
	require.False(t, state.IsNull(), "the state is saved before the settle error is returned")
	require.NotEmpty(t, private, "the record of the prior settings is kept")

	svc.mu.Lock()
	svc.stale = false
	svc.mu.Unlock()
	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, priorStart, svc.start)
	assert.True(t, svc.hideOut)
	assert.False(t, svc.hideIn)
}

func TestBoardChartResource_Create_WriteRefusedKeepsNothing(t *testing.T) {
	svc := &boardChartTestService{patchErr: errors.New("VS403: refused")}
	r := boardChartTestWire(t, svc)
	h := boardChartTestHarness(t, r)
	state, _, diags := h.create(context.Background(), boardChartTestPlan(t, boardChartTestModel(nil, true, false)).Raw)
	require.True(t, diags.HasError())
	assert.True(t, state.IsNull(), "a write the service refused changed nothing: nothing is tracked")
}
