//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var teamIterationDaysOffAdoptionHoliday = teamIterationDaysOffTestRange{"2026-11-02T00:00:00Z", "2026-11-03T00:00:00Z"}

func teamIterationDaysOffAdoptionCreate(t *testing.T, r *TeamIterationDaysOffResource) *resource.CreateResponse {
	t.Helper()
	resp := &resource.CreateResponse{State: teamIterationDaysOffTestEmpty(t)}
	teamAdoptionTestPrivate(t, resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: teamIterationDaysOffTestPlan(t,
		teamIterationDaysOffTestModel(t, types.StringUnknown(), teamIterationDaysOffTestChristmas))}, resp)
	return resp
}

func teamIterationDaysOffAdoptionDelete(t *testing.T, r *TeamIterationDaysOffResource, created *resource.CreateResponse) *resource.DeleteResponse {
	t.Helper()
	req := resource.DeleteRequest{State: teamIterationDaysOffTestState(t,
		teamIterationDaysOffTestModel(t, teamIterationDaysOffTestStoredID(), teamIterationDaysOffTestChristmas))}
	teamAdoptionTestPrivate(t, &req)
	if created != nil {
		teamAdoptionTestSharePrivate(t, created, &req)
	}
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), req, resp)
	return resp
}

// The iteration already had a day off; the service never shows the write. The resource
// is still tracked with its record, and destroying it puts that day off back.
func TestTeamIterationDaysOffResource_Create_KeepsStateAndRecordWhenSettleFails(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetTeamDaysOff(gomock.Any(), gomock.Any()).Return(teamIterationDaysOffTestAPI(t, teamIterationDaysOffAdoptionHoliday), nil).AnyTimes()
	mock.EXPECT().UpdateTeamDaysOff(gomock.Any(), gomock.Any()).Return(teamIterationDaysOffTestAPI(t, teamIterationDaysOffTestChristmas), nil)

	r := teamIterationDaysOffTestResource(mock)
	r.settle = boardChartSettleConfig{timeout: 30 * time.Millisecond, interval: time.Millisecond}
	created := teamIterationDaysOffAdoptionCreate(t, r)
	require.True(t, created.Diagnostics.HasError())
	require.False(t, created.State.Raw.IsNull(), "the state must be kept so Terraform tracks the resource")

	var restored []work.DateRange
	mock.EXPECT().UpdateTeamDaysOff(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args work.UpdateTeamDaysOffArgs) (*work.TeamSettingsDaysOff, error) {
			restored = *args.DaysOffPatch.DaysOff
			return teamIterationDaysOffTestAPI(t, teamIterationDaysOffAdoptionHoliday), nil
		},
	)
	deleted := teamIterationDaysOffAdoptionDelete(t, r, created)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
	require.Len(t, restored, 1)
	assert.Equal(t, "2026-11-02T00:00:00Z", restored[0].Start.Time.UTC().Format(time.RFC3339))
}

func TestTeamIterationDaysOffResource_Create_ReportsAnIterationThatDoesNotExist(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetTeamDaysOff(gomock.Any(), gomock.Any()).Return(nil, teamIterationDaysOffTestHTTPError(http.StatusNotFound))
	created := teamIterationDaysOffAdoptionCreate(t, teamIterationDaysOffTestResource(mock))
	require.True(t, created.Diagnostics.HasError())
	assert.Contains(t, created.Diagnostics.Errors()[0].Summary(), "Iteration not found")
}

// teamIterationDaysOffAdoptionFake serves one iteration whose days off start as the holiday. A write
// replaces them, unless fail says the n-th write (counted from 1) is refused.
func teamIterationDaysOffAdoptionFake(t *testing.T, mock *azdosdkmocks.MockWorkClient, fail func(n int) error) **work.TeamSettingsDaysOff {
	t.Helper()
	live := teamIterationDaysOffTestAPI(t, teamIterationDaysOffAdoptionHoliday)
	writes := 0
	mock.EXPECT().GetTeamDaysOff(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, work.GetTeamDaysOffArgs) (*work.TeamSettingsDaysOff, error) { return live, nil },
	).AnyTimes()
	mock.EXPECT().UpdateTeamDaysOff(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args work.UpdateTeamDaysOffArgs) (*work.TeamSettingsDaysOff, error) {
			writes++
			if fail != nil {
				if err := fail(writes); err != nil {
					return nil, err
				}
			}
			live = &work.TeamSettingsDaysOff{DaysOff: args.DaysOffPatch.DaysOff}
			return live, nil
		},
	).AnyTimes()
	return &live
}

func TestTeamIterationDaysOffResource_Delete_RestoresTheRecordedListAndReadsItBack(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	live := teamIterationDaysOffAdoptionFake(t, mock, nil)

	r := teamIterationDaysOffTestResource(mock)
	created := teamIterationDaysOffAdoptionCreate(t, r)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)
	assert.Equal(t, []teamIterationDaysOffTestRange{teamIterationDaysOffTestChristmas}, teamIterationDaysOffTestRanges(t, created.State))

	deleted := teamIterationDaysOffAdoptionDelete(t, r, created)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
	got, err := teamIterationDaysOffFromAPI(*live)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "2026-11-02T00:00:00Z", got[0].Start.Format(time.RFC3339), "the iteration has its own day off again")
}

func TestTeamIterationDaysOffResource_Delete_ReportsTheServiceRefusingTheRecordedList(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	teamIterationDaysOffAdoptionFake(t, mock, func(n int) error {
		if n == 2 {
			return errors.New("TF401234: the day off is outside the iteration")
		}
		return nil
	})
	r := teamIterationDaysOffTestResource(mock)
	created := teamIterationDaysOffAdoptionCreate(t, r)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)

	deleted := teamIterationDaysOffAdoptionDelete(t, r, created)
	require.True(t, deleted.Diagnostics.HasError())
	assert.Contains(t, deleted.Diagnostics.Errors()[0].Detail(), "TF401234")
}

func TestTeamIterationDaysOffResource_Delete_ImportedResourceLeavesTheDaysOff(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl) // no expectation: any call fails the test
	deleted := teamIterationDaysOffAdoptionDelete(t, teamIterationDaysOffTestResource(mock), nil)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
}

func TestTeamIterationDaysOffResource_Delete_NotFoundIsFine(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	teamIterationDaysOffAdoptionFake(t, mock, func(n int) error {
		if n == 2 {
			return teamIterationDaysOffTestHTTPError(http.StatusNotFound)
		}
		return nil
	})
	r := teamIterationDaysOffTestResource(mock)
	created := teamIterationDaysOffAdoptionCreate(t, r)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)
	deleted := teamIterationDaysOffAdoptionDelete(t, r, created)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
}
