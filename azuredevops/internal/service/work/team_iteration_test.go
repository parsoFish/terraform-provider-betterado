//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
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
	teamIterationTestProjectID   = "6ddb680c-093d-4953-9561-2266eb7af800"
	teamIterationTestTeamID      = "11111111-2222-3333-4444-555555555555"
	teamIterationTestIterationID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
)

var teamIterationTestFastSettle = teamIterationSettleConfig{timeout: 2 * time.Second, interval: time.Millisecond, stableReads: 2}

func teamIterationTestNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
}

func teamIterationTestUUID() uuid.UUID {
	return uuid.MustParse(teamIterationTestIterationID)
}

func teamIterationTestIteration() *adowork.TeamSettingsIteration {
	id := teamIterationTestUUID()
	frame := adowork.TimeFrameValues.Future
	start := azuredevops.Time{Time: time.Date(2031, 3, 3, 0, 0, 0, 0, time.UTC)}
	finish := azuredevops.Time{Time: time.Date(2031, 3, 14, 0, 0, 0, 0, time.UTC)}
	return &adowork.TeamSettingsIteration{
		Id:   &id,
		Name: converter.String("Sprint 7"),
		Path: converter.String(`Fabrikam\Sprint 7`),
		Attributes: &adowork.TeamIterationAttributes{
			StartDate: &start, FinishDate: &finish, TimeFrame: &frame,
		},
	}
}

func teamIterationTestArgs() adowork.GetTeamIterationArgs {
	id := teamIterationTestUUID()
	return adowork.GetTeamIterationArgs{
		Project: converter.String(teamIterationTestProjectID),
		Team:    converter.String(teamIterationTestTeamID),
		Id:      &id,
	}
}

func teamIterationTestResource(mock *azdosdkmocks.MockWorkClient) *TeamIterationResource {
	return &TeamIterationResource{
		client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()},
		settle: teamIterationTestFastSettle,
	}
}

func teamIterationTestResourceSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewTeamIterationResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func teamIterationTestModelValue(m teamIterationModel) tftypes.Value {
	str := func(v interface {
		IsNull() bool
		ValueString() string
	},
	) tftypes.Value {
		if v.IsNull() {
			return tftypes.NewValue(tftypes.String, nil)
		}
		return tftypes.NewValue(tftypes.String, v.ValueString())
	}
	return tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"id": tftypes.String, "project_id": tftypes.String, "team_id": tftypes.String, "iteration_id": tftypes.String,
		"name": tftypes.String, "path": tftypes.String, "start_date": tftypes.String, "finish_date": tftypes.String,
		"time_frame": tftypes.String,
	}}, map[string]tftypes.Value{
		"id": str(m.ID), "project_id": str(m.ProjectID), "team_id": str(m.TeamID), "iteration_id": str(m.IterationID),
		"name": str(m.Name), "path": str(m.Path), "start_date": str(m.StartDate), "finish_date": str(m.FinishDate),
		"time_frame": str(m.TimeFrame),
	})
}

func teamIterationTestPlanModel() teamIterationModel {
	m, _ := teamIterationFlatten(teamIterationTestProjectID, teamIterationTestTeamID, teamIterationTestIterationID, teamIterationTestIteration())
	// A plan holds the computed attributes unknown; only the arguments are known.
	return teamIterationModel{
		ProjectID: m.ProjectID, TeamID: m.TeamID, IterationID: m.IterationID,
	}
}

func teamIterationTestCreate(t *testing.T, r *TeamIterationResource) *resource.CreateResponse {
	t.Helper()
	s := teamIterationTestResourceSchema(t).Schema
	planModel := teamIterationTestPlanModel()
	raw := tftypes.NewValue(s.Type().TerraformType(context.Background()), map[string]tftypes.Value{
		"id":           tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"project_id":   tftypes.NewValue(tftypes.String, planModel.ProjectID.ValueString()),
		"team_id":      tftypes.NewValue(tftypes.String, planModel.TeamID.ValueString()),
		"iteration_id": tftypes.NewValue(tftypes.String, planModel.IterationID.ValueString()),
		"name":         tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"path":         tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"start_date":   tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"finish_date":  tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"time_frame":   tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
	})
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: raw}}, resp)
	return resp
}

func teamIterationTestState(t *testing.T) tfsdk.State {
	t.Helper()
	s := teamIterationTestResourceSchema(t).Schema
	m, err := teamIterationFlatten(teamIterationTestProjectID, teamIterationTestTeamID, teamIterationTestIterationID, teamIterationTestIteration())
	require.NoError(t, err)
	return tfsdk.State{Schema: s, Raw: teamIterationTestModelValue(m)}
}

func TestTeamIterationResource_Schema(t *testing.T) {
	s := teamIterationTestResourceSchema(t).Schema
	for _, n := range []string{"project_id", "team_id", "iteration_id"} {
		require.Contains(t, s.Attributes, n)
		assert.True(t, s.Attributes[n].IsRequired(), n)
	}
	for _, n := range []string{"id", "name", "path", "start_date", "finish_date", "time_frame"} {
		require.Contains(t, s.Attributes, n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
		assert.False(t, s.Attributes[n].IsOptional(), n)
	}
}

func TestTeamIterationResource_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	id := teamIterationTestUUID()
	mock.EXPECT().PostTeamIteration(gomock.Any(), adowork.PostTeamIterationArgs{
		Project:   converter.String(teamIterationTestProjectID),
		Team:      converter.String(teamIterationTestTeamID),
		Iteration: &adowork.TeamSettingsIteration{Id: &id},
	}).Return(teamIterationTestIteration(), nil)
	// The service shows the iteration on the reads that follow.
	mock.EXPECT().GetTeamIteration(gomock.Any(), teamIterationTestArgs()).Return(teamIterationTestIteration(), nil).Times(2)

	resp := teamIterationTestCreate(t, teamIterationTestResource(mock))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got teamIterationModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, teamIterationTestProjectID+"/"+teamIterationTestTeamID+"/"+teamIterationTestIterationID, got.ID.ValueString())
	assert.Equal(t, "Sprint 7", got.Name.ValueString())
	assert.Equal(t, `Fabrikam\Sprint 7`, got.Path.ValueString())
	assert.Equal(t, "2031-03-03T00:00:00Z", got.StartDate.ValueString())
	assert.Equal(t, "2031-03-14T00:00:00Z", got.FinishDate.ValueString())
	assert.Equal(t, "future", got.TimeFrame.ValueString())
}

// The service can answer 404 for a team iteration it has just accepted: Create waits
// for the reads to show it rather than returning, so the refresh that follows the
// apply does not drop the resource.
func TestTeamIterationResource_Create_WaitsForAStaleRead(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().PostTeamIteration(gomock.Any(), gomock.Any()).Return(teamIterationTestIteration(), nil)
	gomock.InOrder(
		mock.EXPECT().GetTeamIteration(gomock.Any(), teamIterationTestArgs()).Return(nil, teamIterationTestNotFound()),
		mock.EXPECT().GetTeamIteration(gomock.Any(), teamIterationTestArgs()).Return(nil, teamIterationTestNotFound()),
		mock.EXPECT().GetTeamIteration(gomock.Any(), teamIterationTestArgs()).Return(teamIterationTestIteration(), nil).Times(2),
	)

	resp := teamIterationTestCreate(t, teamIterationTestResource(mock))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestTeamIterationResource_Create_UsesTheSettledReadWhenTheResponseIsBare(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	id := teamIterationTestUUID()
	mock.EXPECT().PostTeamIteration(gomock.Any(), gomock.Any()).Return(&adowork.TeamSettingsIteration{Id: &id}, nil)
	mock.EXPECT().GetTeamIteration(gomock.Any(), teamIterationTestArgs()).Return(teamIterationTestIteration(), nil).Times(2)

	resp := teamIterationTestCreate(t, teamIterationTestResource(mock))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got teamIterationModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Sprint 7", got.Name.ValueString())
}

func TestTeamIterationResource_Create_FailsWhenTheServiceNeverShowsTheWrite(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().PostTeamIteration(gomock.Any(), gomock.Any()).Return(teamIterationTestIteration(), nil)
	mock.EXPECT().GetTeamIteration(gomock.Any(), teamIterationTestArgs()).Return(nil, teamIterationTestNotFound()).AnyTimes()

	r := teamIterationTestResource(mock)
	r.settle = teamIterationSettleConfig{timeout: 20 * time.Millisecond, interval: time.Millisecond, stableReads: 2}
	resp := teamIterationTestCreate(t, r)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "was not visible")
}

func TestTeamIterationResource_Create_ReportsTheServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().PostTeamIteration(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := teamIterationTestCreate(t, teamIterationTestResource(mock))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

// The service loses a write when two are in flight for one team: the writes for a team are
// made one at a time, and writes for two teams do not wait for each other.
func TestTeamIterationResource_Writes_AreSerialisedPerTeam(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	var inFlight, peak atomic.Int32
	mock.EXPECT().PostTeamIteration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, adowork.PostTeamIterationArgs) (*adowork.TeamSettingsIteration, error) {
			now := inFlight.Add(1)
			defer inFlight.Add(-1)
			for {
				seen := peak.Load()
				if now <= seen || peak.CompareAndSwap(seen, now) {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
			return teamIterationTestIteration(), nil
		},
	).Times(4)
	mock.EXPECT().GetTeamIteration(gomock.Any(), gomock.Any()).Return(teamIterationTestIteration(), nil).AnyTimes()

	r := teamIterationTestResource(mock)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp := teamIterationTestCreate(t, r)
			assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		}()
	}
	wg.Wait()
	assert.Equal(t, int32(1), peak.Load(), "two writes for one team were in flight at once")
}

func TestTeamIterationLockTeam_TeamsDoNotWaitForEachOther(t *testing.T) {
	releaseA := teamIterationLockTeam("project", "team-a")
	defer releaseA()
	done := make(chan struct{})
	go func() {
		releaseB := teamIterationLockTeam("project", "team-b")
		releaseB()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the lock of one team blocked another team")
	}
}

func TestTeamIterationResource_Read(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantRemove bool
		wantError  string
	}{
		{name: "found"},
		{name: "deleted outside terraform", err: teamIterationTestNotFound(), wantRemove: true},
		{name: "other errors are returned", err: errors.New("server exploded"), wantError: "server exploded"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mock := azdosdkmocks.NewMockWorkClient(ctrl)
			if tc.err != nil {
				mock.EXPECT().GetTeamIteration(gomock.Any(), teamIterationTestArgs()).Return(nil, tc.err)
			} else {
				mock.EXPECT().GetTeamIteration(gomock.Any(), teamIterationTestArgs()).Return(teamIterationTestIteration(), nil)
			}
			state := teamIterationTestState(t)
			resp := &resource.ReadResponse{State: state}
			teamIterationTestResource(mock).Read(context.Background(), resource.ReadRequest{State: state}, resp)

			if tc.wantError != "" {
				require.True(t, resp.Diagnostics.HasError())
				assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.wantError)
				assert.False(t, resp.State.Raw.IsNull(), "an error must not drop the resource from state")
				return
			}
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, tc.wantRemove, resp.State.Raw.IsNull())
		})
	}
}

func TestTeamIterationResource_Delete_WaitsUntilTheServiceStopsServingIt(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	id := teamIterationTestUUID()
	mock.EXPECT().DeleteTeamIteration(gomock.Any(), adowork.DeleteTeamIterationArgs{
		Project: converter.String(teamIterationTestProjectID),
		Team:    converter.String(teamIterationTestTeamID),
		Id:      &id,
	}).Return(nil)
	// A stale read still serves the iteration, then the service lets go.
	gomock.InOrder(
		mock.EXPECT().GetTeamIteration(gomock.Any(), teamIterationTestArgs()).Return(teamIterationTestIteration(), nil),
		mock.EXPECT().GetTeamIteration(gomock.Any(), teamIterationTestArgs()).Return(nil, teamIterationTestNotFound()).Times(2),
	)

	resp := &resource.DeleteResponse{}
	teamIterationTestResource(mock).Delete(context.Background(), resource.DeleteRequest{State: teamIterationTestState(t)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestTeamIterationResource_Delete_ToleratesAnAlreadyRemovedIteration(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().DeleteTeamIteration(gomock.Any(), gomock.Any()).Return(teamIterationTestNotFound())

	resp := &resource.DeleteResponse{}
	teamIterationTestResource(mock).Delete(context.Background(), resource.DeleteRequest{State: teamIterationTestState(t)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestTeamIterationResource_Delete_ReportsTheServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().DeleteTeamIteration(gomock.Any(), gomock.Any()).Return(errors.New("denied"))

	resp := &resource.DeleteResponse{}
	teamIterationTestResource(mock).Delete(context.Background(), resource.DeleteRequest{State: teamIterationTestState(t)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

func TestTeamIterationResource_Delete_FailsWhenTheServiceKeepsServingIt(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().DeleteTeamIteration(gomock.Any(), gomock.Any()).Return(nil)
	mock.EXPECT().GetTeamIteration(gomock.Any(), teamIterationTestArgs()).Return(teamIterationTestIteration(), nil).AnyTimes()

	r := teamIterationTestResource(mock)
	r.settle = teamIterationSettleConfig{timeout: 20 * time.Millisecond, interval: time.Millisecond, stableReads: 2}
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: teamIterationTestState(t)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "still served")
}

func TestTeamIterationResource_Delete_StopsWaitingWhenTheContextEnds(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	ctx, cancel := context.WithCancel(context.Background())
	mock.EXPECT().DeleteTeamIteration(gomock.Any(), gomock.Any()).Return(nil)
	mock.EXPECT().GetTeamIteration(gomock.Any(), teamIterationTestArgs()).DoAndReturn(
		func(context.Context, adowork.GetTeamIterationArgs) (*adowork.TeamSettingsIteration, error) {
			cancel()
			return teamIterationTestIteration(), nil
		},
	)

	r := teamIterationTestResource(mock)
	r.settle = teamIterationSettleConfig{timeout: 3 * time.Hour, interval: time.Hour, stableReads: 2}
	resp := &resource.DeleteResponse{}
	r.Delete(ctx, resource.DeleteRequest{State: teamIterationTestState(t)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "context canceled")
}

func TestTeamIterationResource_Update_IsRefused(t *testing.T) {
	resp := &resource.UpdateResponse{}
	teamIterationTestResource(azdosdkmocks.NewMockWorkClient(gomock.NewController(t))).Update(context.Background(), resource.UpdateRequest{}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestTeamIterationResource_ImportState(t *testing.T) {
	s := teamIterationTestResourceSchema(t).Schema
	empty := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	id := teamIterationTestProjectID + "/" + teamIterationTestTeamID + "/" + teamIterationTestIterationID

	resp := &resource.ImportStateResponse{State: empty}
	teamIterationTestResource(nil).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got teamIterationModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, id, got.ID.ValueString())
	assert.Equal(t, teamIterationTestProjectID, got.ProjectID.ValueString())
	assert.Equal(t, teamIterationTestTeamID, got.TeamID.ValueString())
	assert.Equal(t, teamIterationTestIterationID, got.IterationID.ValueString())

	for _, bad := range []string{"", "a/b", teamIterationTestProjectID + "/" + teamIterationTestTeamID, id + "/extra", "x/" + teamIterationTestTeamID + "/" + teamIterationTestIterationID} {
		bresp := &resource.ImportStateResponse{State: empty}
		teamIterationTestResource(nil).ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, bresp)
		assert.True(t, bresp.Diagnostics.HasError(), "import id %q must be refused", bad)
	}
}

func TestTeamIterationFlatten(t *testing.T) {
	t.Run("an iteration without dates has null dates", func(t *testing.T) {
		id := teamIterationTestUUID()
		frame := adowork.TimeFrameValues.Current
		got, err := teamIterationFlatten(teamIterationTestProjectID, teamIterationTestTeamID, teamIterationTestIterationID, &adowork.TeamSettingsIteration{
			Id: &id, Name: converter.String("Iteration 1"), Path: converter.String(`Fabrikam\Iteration 1`),
			Attributes: &adowork.TeamIterationAttributes{TimeFrame: &frame},
		})
		require.NoError(t, err)
		assert.True(t, got.StartDate.IsNull())
		assert.True(t, got.FinishDate.IsNull())
		assert.Equal(t, "current", got.TimeFrame.ValueString())
	})
	t.Run("a zero date is null and a local date is rendered in UTC", func(t *testing.T) {
		assert.True(t, teamIterationFormatDate(&time.Time{}).IsNull())
		local := time.Date(2031, 3, 3, 10, 0, 0, 0, time.FixedZone("x", 10*3600))
		assert.Equal(t, "2031-03-03T00:00:00Z", teamIterationFormatDate(&local).ValueString())
	})
	t.Run("another iteration than the one asked for is an error", func(t *testing.T) {
		_, err := teamIterationFlatten(teamIterationTestProjectID, teamIterationTestTeamID, "99999999-bbbb-cccc-dddd-eeeeeeeeeeee", teamIterationTestIteration())
		require.Error(t, err)
	})
	t.Run("no iteration is an error", func(t *testing.T) {
		_, err := teamIterationFlatten(teamIterationTestProjectID, teamIterationTestTeamID, teamIterationTestIterationID, nil)
		require.Error(t, err)
	})
}

func teamIterationTestDataSourceRead(t *testing.T, mock *azdosdkmocks.MockWorkClient) *datasource.ReadResponse {
	t.Helper()
	var sresp datasource.SchemaResponse
	NewTeamIterationDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError(), "%v", sresp.Diagnostics)
	s := sresp.Schema
	raw := tftypes.NewValue(s.Type().TerraformType(context.Background()), map[string]tftypes.Value{
		"id":           tftypes.NewValue(tftypes.String, nil),
		"project_id":   tftypes.NewValue(tftypes.String, teamIterationTestProjectID),
		"team_id":      tftypes.NewValue(tftypes.String, teamIterationTestTeamID),
		"iteration_id": tftypes.NewValue(tftypes.String, teamIterationTestIterationID),
		"name":         tftypes.NewValue(tftypes.String, nil),
		"path":         tftypes.NewValue(tftypes.String, nil),
		"start_date":   tftypes.NewValue(tftypes.String, nil),
		"finish_date":  tftypes.NewValue(tftypes.String, nil),
		"time_frame":   tftypes.NewValue(tftypes.String, nil),
	})
	d := &TeamIterationDataSource{client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: raw}}, resp)
	return resp
}

func TestTeamIterationDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetTeamIteration(gomock.Any(), teamIterationTestArgs()).Return(teamIterationTestIteration(), nil)

	resp := teamIterationTestDataSourceRead(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got teamIterationModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Sprint 7", got.Name.ValueString())
	assert.Equal(t, `Fabrikam\Sprint 7`, got.Path.ValueString())
	assert.Equal(t, "2031-03-03T00:00:00Z", got.StartDate.ValueString())
	assert.Equal(t, "future", got.TimeFrame.ValueString())
	assert.Equal(t, teamIterationTestProjectID+"/"+teamIterationTestTeamID+"/"+teamIterationTestIterationID, got.ID.ValueString())
}

func TestTeamIterationDataSource_Read_Errors(t *testing.T) {
	t.Run("not found names the team and the iteration", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		mock.EXPECT().GetTeamIteration(gomock.Any(), teamIterationTestArgs()).Return(nil, teamIterationTestNotFound())
		resp := teamIterationTestDataSourceRead(t, mock)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), teamIterationTestIterationID)
	})
	t.Run("other errors are returned", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		mock.EXPECT().GetTeamIteration(gomock.Any(), teamIterationTestArgs()).Return(nil, errors.New("server exploded"))
		resp := teamIterationTestDataSourceRead(t, mock)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "server exploded")
	})
}
