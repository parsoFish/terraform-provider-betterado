//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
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
	iterationCapacitiesTestProjectID   = "6ddb680c-093d-4953-9561-2266eb7af800"
	iterationCapacitiesTestIterationID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	iterationCapacitiesTestTeamA       = "11111111-2222-3333-4444-555555555555"
	iterationCapacitiesTestTeamB       = "99999999-2222-3333-4444-555555555555"
)

func iterationCapacitiesTestRollUp() *adowork.IterationCapacity {
	teamA := uuid.MustParse(iterationCapacitiesTestTeamA)
	teamB := uuid.MustParse(iterationCapacitiesTestTeamB)
	// The service answers B before A: the state must not depend on that order.
	return &adowork.IterationCapacity{
		Teams: &[]adowork.TeamCapacityTotals{
			{TeamId: &teamB, TeamCapacityPerDay: iterationCapacitiesTestFloat(2.5), TeamTotalDaysOff: converter.Int(1)},
			{TeamId: &teamA, TeamCapacityPerDay: iterationCapacitiesTestFloat(10), TeamTotalDaysOff: converter.Int(4)},
		},
		TotalIterationCapacityPerDay: iterationCapacitiesTestFloat(12.5),
		TotalIterationDaysOff:        converter.Int(5),
	}
}

func iterationCapacitiesTestArgs() adowork.GetTotalIterationCapacitiesArgs {
	id := uuid.MustParse(iterationCapacitiesTestIterationID)
	return adowork.GetTotalIterationCapacitiesArgs{
		Project:     converter.String(iterationCapacitiesTestProjectID),
		IterationId: &id,
	}
}

func iterationCapacitiesTestFloat(v float64) *float64 { return &v }

func iterationCapacitiesTestTeams(t *testing.T, m iterationCapacitiesModel) []types.Object {
	t.Helper()
	var objs []types.Object
	require.False(t, m.Teams.ElementsAs(context.Background(), &objs, false).HasError())
	return objs
}

func TestIterationCapacitiesFlatten_AllFields(t *testing.T) {
	got, err := iterationCapacitiesFlatten(iterationCapacitiesTestProjectID, iterationCapacitiesTestIterationID, iterationCapacitiesTestRollUp())
	require.NoError(t, err)

	assert.Equal(t, iterationCapacitiesTestProjectID+"/"+iterationCapacitiesTestIterationID, got.ID.ValueString())
	assert.Equal(t, 12.5, got.TotalIterationCapacityPerDay.ValueFloat64())
	assert.Equal(t, int64(5), got.TotalIterationDaysOff.ValueInt64())

	teams := iterationCapacitiesTestTeams(t, got)
	require.Len(t, teams, 2)
	first := teams[0].Attributes()
	second := teams[1].Attributes()
	assert.Equal(t, types.StringValue(iterationCapacitiesTestTeamA), first["team_id"], "teams are ordered by id")
	assert.Equal(t, types.Float64Value(10), first["team_capacity_per_day"])
	assert.Equal(t, types.Int64Value(4), first["team_total_days_off"])
	assert.Equal(t, types.StringValue(iterationCapacitiesTestTeamB), second["team_id"])
	assert.Equal(t, types.Float64Value(2.5), second["team_capacity_per_day"])
	assert.Equal(t, types.Int64Value(1), second["team_total_days_off"])
}

func TestIterationCapacitiesFlatten_OmittedValuesAreNull(t *testing.T) {
	teamA := uuid.MustParse(iterationCapacitiesTestTeamA)
	got, err := iterationCapacitiesFlatten(iterationCapacitiesTestProjectID, iterationCapacitiesTestIterationID, &adowork.IterationCapacity{
		Teams: &[]adowork.TeamCapacityTotals{{TeamId: &teamA}, {}},
	})
	require.NoError(t, err)
	assert.True(t, got.TotalIterationCapacityPerDay.IsNull())
	assert.True(t, got.TotalIterationDaysOff.IsNull())
	teams := iterationCapacitiesTestTeams(t, got)
	require.Len(t, teams, 2)
	assert.True(t, teams[0].Attributes()["team_id"].IsNull(), "an entry without id sorts first")
	assert.True(t, teams[1].Attributes()["team_capacity_per_day"].IsNull())
	assert.True(t, teams[1].Attributes()["team_total_days_off"].IsNull())
}

func TestIterationCapacitiesFlatten_NoTeamsIsEmptyList(t *testing.T) {
	got, err := iterationCapacitiesFlatten(iterationCapacitiesTestProjectID, iterationCapacitiesTestIterationID, &adowork.IterationCapacity{})
	require.NoError(t, err)
	assert.False(t, got.Teams.IsNull())
	assert.Empty(t, got.Teams.Elements())
}

func TestIterationCapacitiesFlatten_NilIsAnError(t *testing.T) {
	_, err := iterationCapacitiesFlatten(iterationCapacitiesTestProjectID, iterationCapacitiesTestIterationID, nil)
	require.Error(t, err)
}

func iterationCapacitiesTestRead(t *testing.T, mock *azdosdkmocks.MockWorkClient, projectID, iterationID string) *datasource.ReadResponse {
	t.Helper()
	var sresp datasource.SchemaResponse
	NewIterationCapacitiesDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError(), "%v", sresp.Diagnostics)
	s := sresp.Schema
	teamType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"team_id": tftypes.String, "team_capacity_per_day": tftypes.Number, "team_total_days_off": tftypes.Number,
	}}
	raw := tftypes.NewValue(s.Type().TerraformType(context.Background()), map[string]tftypes.Value{
		"id":                               tftypes.NewValue(tftypes.String, nil),
		"project_id":                       tftypes.NewValue(tftypes.String, projectID),
		"iteration_id":                     tftypes.NewValue(tftypes.String, iterationID),
		"total_iteration_capacity_per_day": tftypes.NewValue(tftypes.Number, nil),
		"total_iteration_days_off":         tftypes.NewValue(tftypes.Number, nil),
		"teams":                            tftypes.NewValue(tftypes.List{ElementType: teamType}, nil),
	})
	d := &IterationCapacitiesDataSource{client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: raw}}, resp)
	return resp
}

func TestIterationCapacitiesDataSource_Read(t *testing.T) {
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetTotalIterationCapacities(gomock.Any(), iterationCapacitiesTestArgs()).Return(iterationCapacitiesTestRollUp(), nil)

	resp := iterationCapacitiesTestRead(t, mock, iterationCapacitiesTestProjectID, iterationCapacitiesTestIterationID)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got iterationCapacitiesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, 12.5, got.TotalIterationCapacityPerDay.ValueFloat64())
	assert.Equal(t, int64(5), got.TotalIterationDaysOff.ValueInt64())
	assert.Len(t, got.Teams.Elements(), 2)
	assert.Equal(t, iterationCapacitiesTestProjectID+"/"+iterationCapacitiesTestIterationID, got.ID.ValueString())
}

func TestIterationCapacitiesDataSource_Read_Errors(t *testing.T) {
	t.Run("not found names the iteration", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		mock.EXPECT().GetTotalIterationCapacities(gomock.Any(), iterationCapacitiesTestArgs()).
			Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)})
		resp := iterationCapacitiesTestRead(t, mock, iterationCapacitiesTestProjectID, iterationCapacitiesTestIterationID)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), iterationCapacitiesTestIterationID)
	})
	t.Run("other errors are returned", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		mock.EXPECT().GetTotalIterationCapacities(gomock.Any(), iterationCapacitiesTestArgs()).Return(nil, errors.New("server exploded"))
		resp := iterationCapacitiesTestRead(t, mock, iterationCapacitiesTestProjectID, iterationCapacitiesTestIterationID)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "server exploded")
	})
	t.Run("an empty response is an error, not an empty state", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		mock.EXPECT().GetTotalIterationCapacities(gomock.Any(), iterationCapacitiesTestArgs()).Return(nil, nil)
		resp := iterationCapacitiesTestRead(t, mock, iterationCapacitiesTestProjectID, iterationCapacitiesTestIterationID)
		require.True(t, resp.Diagnostics.HasError())
	})
	t.Run("an iteration id that is not a UUID is refused without a call", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
		resp := iterationCapacitiesTestRead(t, mock, iterationCapacitiesTestProjectID, "not-a-uuid")
		require.True(t, resp.Diagnostics.HasError())
	})
}

func TestIterationCapacitiesDataSource_SchemaRejectsMalformedIDs(t *testing.T) {
	assert.True(t, iterationCapacitiesUUIDPattern.MatchString(iterationCapacitiesTestIterationID))
	assert.False(t, iterationCapacitiesUUIDPattern.MatchString("Iteration 1"))
	assert.False(t, iterationCapacitiesUUIDPattern.MatchString(""))
	assert.False(t, iterationCapacitiesUUIDPattern.MatchString(iterationCapacitiesTestIterationID+"x"))
}
