//go:build all || dashboard

package dashboard

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/dashboardextras"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// dashboardPositionFakeGroups is a dashboardextras.Client that answers with a
// fixed group and records the calls.
type dashboardPositionFakeGroups struct {
	group *azdodashboard.DashboardGroup
	err   error
	calls []dashboardextras.GetDashboardGroupArgs
}

func (f *dashboardPositionFakeGroups) GetDashboardGroup(_ context.Context, a dashboardextras.GetDashboardGroupArgs) (*azdodashboard.DashboardGroup, error) {
	f.calls = append(f.calls, a)
	return f.group, f.err
}

func dashboardPositionEntry(id uuid.UUID, name string, position int) azdodashboard.DashboardGroupEntry {
	return azdodashboard.DashboardGroupEntry{Id: &id, Name: converter.String(name), Position: &position, ETag: converter.String("7")}
}

func TestDashboardWithPosition_ChangesOnlyTheNamedEntry(t *testing.T) {
	t.Parallel()
	other := uuid.New()
	in := []azdodashboard.DashboardGroupEntry{
		dashboardPositionEntry(dashboardCRUDTestDashboard, "mine", 1),
		dashboardPositionEntry(other, "other", 2),
	}
	out, found := dashboardWithPosition(in, dashboardCRUDTestDashboard, 5)
	require.True(t, found)
	assert.Equal(t, 5, *out[0].Position)
	assert.Equal(t, 2, *out[1].Position)
	assert.Equal(t, "other", *out[1].Name)
	assert.Equal(t, "7", *out[1].ETag, "an entry is written back as it was read")
	assert.Equal(t, 1, *in[0].Position, "the input is not modified")

	_, found = dashboardWithPosition(in, uuid.New(), 5)
	assert.False(t, found)
}

// dashboardPositionRecorder records what the mocked dashboard client was sent.
type dashboardPositionRecorder struct {
	groupSent         *azdodashboard.DashboardGroup
	groupBeforeSingle bool
	singleSent        bool
}

func dashboardPositionClient(t *testing.T, fake *dashboardPositionFakeGroups) (*DashboardResource, *azdosdkmocks.MockDashboardClient) {
	t.Helper()
	dashboardCRUDTestConverge(t)
	mock := azdosdkmocks.NewMockDashboardClient(gomock.NewController(t))
	return &DashboardResource{client: &client.AggregatedClient{DashboardClient: mock, DashboardClientExtra: fake, Ctx: context.Background()}}, mock
}

func dashboardPositionModels(planPosition, statePosition int64) (state, plan dashboardModel) {
	state = dashboardCRUDTestModel()
	state.Position = types.Int64Value(statePosition)
	plan = dashboardCRUDTestModel()
	plan.Position = types.Int64Value(planPosition)
	plan.ETag = types.StringUnknown()
	plan.ModifiedBy = types.StringUnknown()
	plan.ModifiedDate = types.StringUnknown()
	plan.WidgetIDs = types.ListUnknown(types.StringType)
	plan.GlobalParametersConfig = types.StringUnknown()
	return state, plan
}

func dashboardPositionUpdate(t *testing.T, fake *dashboardPositionFakeGroups, statePosition, planPosition int64) (*resource.UpdateResponse, *dashboardPositionRecorder) {
	t.Helper()
	r, mock := dashboardPositionClient(t, fake)
	rec := &dashboardPositionRecorder{}
	if statePosition != planPosition {
		mock.EXPECT().ReplaceDashboards(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a azdodashboard.ReplaceDashboardsArgs) (*azdodashboard.DashboardGroup, error) {
			rec.groupSent = a.Group
			rec.groupBeforeSingle = !rec.singleSent
			return &azdodashboard.DashboardGroup{}, nil
		})
	}
	mock.EXPECT().ReplaceDashboard(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, _ azdodashboard.ReplaceDashboardArgs) (*azdodashboard.Dashboard, error) {
		rec.singleSent = true
		return &azdodashboard.Dashboard{}, nil
	})
	seen := dashboardCRUDTestAPI()
	seen.Position = converter.Int(int(planPosition))
	mock.EXPECT().GetDashboard(gomock.Any(), gomock.Any()).Return(seen, nil)

	state, plan := dashboardPositionModels(planPosition, statePosition)
	resp := &resource.UpdateResponse{State: dashboardCRUDTestState(t, state)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: dashboardCRUDTestPlanFor(t, plan), State: dashboardCRUDTestState(t, state)}, resp)
	return resp, rec
}

func TestDashboardUpdate_MovesThePositionThroughTheGroup(t *testing.T) {
	other := uuid.New()
	fake := &dashboardPositionFakeGroups{group: &azdodashboard.DashboardGroup{DashboardEntries: &[]azdodashboard.DashboardGroupEntry{
		dashboardPositionEntry(other, "other", 1),
		dashboardPositionEntry(dashboardCRUDTestDashboard, "Overview", 2),
	}}}
	resp, rec := dashboardPositionUpdate(t, fake, 2, 4)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.calls, 1)
	require.NotNil(t, rec.groupSent, "the position goes through the group write")
	entries := *rec.groupSent.DashboardEntries
	require.Len(t, entries, 2, "every entry is written back, or the service removes it")
	assert.Equal(t, other, *entries[0].Id)
	assert.Equal(t, 1, *entries[0].Position)
	assert.Equal(t, 4, *entries[1].Position)
	assert.True(t, rec.groupBeforeSingle, "the group write precedes the single-dashboard write")
}

func TestDashboardUpdate_DoesNotTouchTheGroupWhenThePositionIsUnchanged(t *testing.T) {
	fake := &dashboardPositionFakeGroups{}
	resp, rec := dashboardPositionUpdate(t, fake, 2, 2)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, fake.calls)
	assert.Nil(t, rec.groupSent)
}

func TestDashboardUpdate_FailsWhenTheDashboardIsNotInItsGroup(t *testing.T) {
	fake := &dashboardPositionFakeGroups{group: &azdodashboard.DashboardGroup{DashboardEntries: &[]azdodashboard.DashboardGroupEntry{
		dashboardPositionEntry(uuid.New(), "other", 1),
	}}}
	// The mock has no expectations: any write or read fails the test.
	r, _ := dashboardPositionClient(t, fake)
	state, plan := dashboardPositionModels(9, 2)
	resp := &resource.UpdateResponse{State: dashboardCRUDTestState(t, state)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: dashboardCRUDTestPlanFor(t, plan), State: dashboardCRUDTestState(t, state)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestDashboardUpdate_ReturnsTheGroupReadError(t *testing.T) {
	fake := &dashboardPositionFakeGroups{err: errors.New("boom")}
	r, _ := dashboardPositionClient(t, fake)
	state, plan := dashboardPositionModels(9, 2)
	resp := &resource.UpdateResponse{State: dashboardCRUDTestState(t, state)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: dashboardCRUDTestPlanFor(t, plan), State: dashboardCRUDTestState(t, state)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}
