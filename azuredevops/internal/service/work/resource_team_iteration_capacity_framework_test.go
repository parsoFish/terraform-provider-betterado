//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	teamIterationCapacityTestProject   = "22222222-2222-2222-2222-222222222222"
	teamIterationCapacityTestTeam      = "33333333-3333-3333-3333-333333333333"
	teamIterationCapacityTestIteration = "44444444-4444-4444-4444-444444444444"
	teamIterationCapacityTestAlice     = "55555555-5555-5555-5555-555555555555"
	teamIterationCapacityTestBob       = "66666666-6666-6666-6666-666666666666"
)

func teamIterationCapacityTestSchema(t *testing.T) (resource.SchemaResponse, tftypes.Type) {
	t.Helper()
	ctx := context.Background()
	var resp resource.SchemaResponse
	NewTeamIterationCapacityResource().Schema(ctx, resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp, resp.Schema.Type().TerraformType(ctx)
}

// teamIterationCapacityTestNewResource returns a resource over a mocked work
// client and makes the stale-read poll fast.
func teamIterationCapacityTestNewResource(t *testing.T) (*TeamIterationCapacityResource, *azdosdkmocks.MockWorkClient) {
	t.Helper()
	interval, timeout := teamIterationCapacityPollInterval, teamIterationCapacityPollTimeout
	teamIterationCapacityPollInterval, teamIterationCapacityPollTimeout = time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { teamIterationCapacityPollInterval, teamIterationCapacityPollTimeout = interval, timeout })

	ctrl := gomock.NewController(t)
	work := azdosdkmocks.NewMockWorkClient(ctrl)
	return &TeamIterationCapacityResource{client: &client.AggregatedClient{WorkClient: work, Ctx: context.Background()}}, work
}

// teamIterationCapacityTestMember is one planned member: activities as name to hours.
type teamIterationCapacityTestMember struct {
	id         string
	activities map[string]float64
	daysOff    [][2]string
}

func teamIterationCapacityTestMembersSet(t *testing.T, members ...teamIterationCapacityTestMember) types.Set {
	t.Helper()
	elemType := types.ObjectType{AttrTypes: teamIterationCapacityMemberAttrTypes}
	elems := []attr.Value{}
	for _, m := range members {
		acts := types.SetNull(types.ObjectType{AttrTypes: teamIterationCapacityActivityAttrTypes})
		if len(m.activities) > 0 {
			vals := []attr.Value{}
			for name, v := range m.activities {
				obj, diags := types.ObjectValue(teamIterationCapacityActivityAttrTypes, map[string]attr.Value{
					"name": types.StringValue(name), "capacity_per_day": types.Float64Value(v),
				})
				require.False(t, diags.HasError(), "%v", diags)
				vals = append(vals, obj)
			}
			set, diags := types.SetValue(types.ObjectType{AttrTypes: teamIterationCapacityActivityAttrTypes}, vals)
			require.False(t, diags.HasError(), "%v", diags)
			acts = set
		}
		off := types.SetNull(types.ObjectType{AttrTypes: teamIterationCapacityDayOffAttrTypes})
		if len(m.daysOff) > 0 {
			vals := []attr.Value{}
			for _, r := range m.daysOff {
				obj, diags := types.ObjectValue(teamIterationCapacityDayOffAttrTypes, map[string]attr.Value{
					"start": types.StringValue(r[0]), "end": types.StringValue(r[1]),
				})
				require.False(t, diags.HasError(), "%v", diags)
				vals = append(vals, obj)
			}
			set, diags := types.SetValue(types.ObjectType{AttrTypes: teamIterationCapacityDayOffAttrTypes}, vals)
			require.False(t, diags.HasError(), "%v", diags)
			off = set
		}
		obj, diags := types.ObjectValue(teamIterationCapacityMemberAttrTypes, map[string]attr.Value{
			"team_member_id": types.StringValue(m.id), "activities": acts, "days_off": off,
		})
		require.False(t, diags.HasError(), "%v", diags)
		elems = append(elems, obj)
	}
	set, diags := types.SetValue(elemType, elems)
	require.False(t, diags.HasError(), "%v", diags)
	return set
}

// teamIterationCapacityTestPlanModel is the model Terraform plans: the computed
// attributes are unknown.
func teamIterationCapacityTestPlanModel(t *testing.T, members ...teamIterationCapacityTestMember) teamIterationCapacityModel {
	t.Helper()
	return teamIterationCapacityModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(teamIterationCapacityTestProject),
		TeamID:              types.StringValue(teamIterationCapacityTestTeam),
		IterationID:         types.StringValue(teamIterationCapacityTestIteration),
		TeamMembers:         teamIterationCapacityTestMembersSet(t, members...),
		TotalCapacityPerDay: types.Float64Unknown(),
		TotalDaysOff:        types.Int64Unknown(),
	}
}

func teamIterationCapacityTestRaw(t *testing.T, m teamIterationCapacityModel) tftypes.Value {
	t.Helper()
	resp, typ := teamIterationCapacityTestSchema(t)
	plan := tfsdk.Plan{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func teamIterationCapacityTestStateModel(t *testing.T, raw tftypes.Value) teamIterationCapacityModel {
	t.Helper()
	resp, _ := teamIterationCapacityTestSchema(t)
	state := tfsdk.State{Schema: resp.Schema, Raw: raw}
	var m teamIterationCapacityModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	return m
}

func teamIterationCapacityTestFloat32(v float32) *float32 { return &v }

// teamIterationCapacityTestAPIMember is a member capacity as the service returns it.
func teamIterationCapacityTestAPIMember(id string, activities map[string]float32, daysOff ...[2]time.Time) azwork.TeamMemberCapacityIdentityRef {
	acts := []azwork.Activity{}
	for name, v := range activities {
		acts = append(acts, azwork.Activity{Name: converter.String(name), CapacityPerDay: teamIterationCapacityTestFloat32(v)})
	}
	if len(acts) == 0 {
		acts = teamIterationCapacityNoActivities()
	}
	off := []azwork.DateRange{}
	for _, r := range daysOff {
		off = append(off, azwork.DateRange{Start: &azuredevops.Time{Time: r[0]}, End: &azuredevops.Time{Time: r[1]}})
	}
	return azwork.TeamMemberCapacityIdentityRef{
		Activities: &acts,
		DaysOff:    &off,
		TeamMember: &webapi.IdentityRef{
			Id:          converter.String(id),
			DisplayName: converter.String("Fabrikam " + id[:1]),
			Descriptor:  converter.String("aad.desc" + id[:1]),
		},
	}
}

func teamIterationCapacityTestAPI(perDay float64, daysOff int, members ...azwork.TeamMemberCapacityIdentityRef) *azwork.TeamCapacity {
	return &azwork.TeamCapacity{TeamMembers: &members, TotalCapacityPerDay: &perDay, TotalDaysOff: &daysOff}
}

func teamIterationCapacityTestNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound), Message: converter.String("not found")}
}

// ── Create / Update ───────────────────────────────────────────────────────────

func TestTeamIterationCapacityResource_Create_ReplacesAndBuildsStateFromTheSettledRead(t *testing.T) {
	r, work := teamIterationCapacityTestNewResource(t)
	ctx := context.Background()
	resp, typ := teamIterationCapacityTestSchema(t)

	start, _ := time.Parse(time.RFC3339, "2026-12-07T00:00:00Z")
	end, _ := time.Parse(time.RFC3339, "2026-12-08T00:00:00Z")
	work.EXPECT().ReplaceCapacitiesWithIdentityRef(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.ReplaceCapacitiesWithIdentityRefArgs) (*[]azwork.TeamMemberCapacityIdentityRef, error) {
			assert.Equal(t, teamIterationCapacityTestProject, *args.Project)
			assert.Equal(t, teamIterationCapacityTestTeam, *args.Team)
			assert.Equal(t, teamIterationCapacityTestIteration, args.IterationId.String())
			require.Len(t, *args.Capacities, 2)
			byID := map[string]azwork.TeamMemberCapacityIdentityRef{}
			for _, c := range *args.Capacities {
				byID[*c.TeamMember.Id] = c
			}
			alice := byID[teamIterationCapacityTestAlice]
			require.Len(t, *alice.Activities, 1)
			assert.Equal(t, "Testing", *(*alice.Activities)[0].Name)
			assert.Equal(t, float32(6.4), *(*alice.Activities)[0].CapacityPerDay)
			require.Len(t, *alice.DaysOff, 1)
			assert.True(t, start.Equal((*alice.DaysOff)[0].Start.Time))
			bob := byID[teamIterationCapacityTestBob]
			require.Len(t, *bob.Activities, 1, "a member without activities is sent the service's nameless zero-hour activity")
			assert.Nil(t, (*bob.Activities)[0].Name)
			assert.Equal(t, float32(0), *(*bob.Activities)[0].CapacityPerDay)
			assert.Empty(t, *bob.DaysOff)
			return args.Capacities, nil
		},
	)
	work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).Return(
		teamIterationCapacityTestAPI(
			6.4, 1,
			teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, map[string]float32{"Testing": 6.4}, [2]time.Time{start, end}),
			teamIterationCapacityTestAPIMember(teamIterationCapacityTestBob, nil),
		), nil,
	)

	plan := tfsdk.Plan{Schema: resp.Schema, Raw: teamIterationCapacityTestRaw(t, teamIterationCapacityTestPlanModel(
		t,
		teamIterationCapacityTestMember{id: teamIterationCapacityTestAlice, activities: map[string]float64{"Testing": 6.4}, daysOff: [][2]string{{"2026-12-07T00:00:00Z", "2026-12-08T00:00:00Z"}}},
		teamIterationCapacityTestMember{id: teamIterationCapacityTestBob},
	))}
	cresp := resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &cresp)
	require.False(t, cresp.Diagnostics.HasError(), "%v", cresp.Diagnostics)

	got := teamIterationCapacityTestStateModel(t, cresp.State.Raw)
	assert.Equal(t, teamIterationCapacityTestProject+"/"+teamIterationCapacityTestTeam+"/"+teamIterationCapacityTestIteration, got.ID.ValueString())
	assert.Equal(t, 6.4, got.TotalCapacityPerDay.ValueFloat64())
	assert.Equal(t, int64(1), got.TotalDaysOff.ValueInt64())
	assert.Len(t, got.TeamMembers.Elements(), 2, "a listed member with no capacity stays in state")
}

// The stale-read case: the first reads after the replace still show the old
// capacities, so state must wait for the written ones.
func TestTeamIterationCapacityResource_Update_WaitsOutAStaleRead(t *testing.T) {
	r, work := teamIterationCapacityTestNewResource(t)
	ctx := context.Background()
	resp, typ := teamIterationCapacityTestSchema(t)

	work.EXPECT().ReplaceCapacitiesWithIdentityRef(gomock.Any(), gomock.Any()).Return(&[]azwork.TeamMemberCapacityIdentityRef{}, nil)
	stale := teamIterationCapacityTestAPI(2, 0,
		teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, map[string]float32{"Development": 2}))
	fresh := teamIterationCapacityTestAPI(7.25, 0,
		teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, map[string]float32{"Development": 7.25}))
	gomock.InOrder(
		work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).Return(stale, nil).Times(2),
		work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).Return(fresh, nil),
	)

	plan := tfsdk.Plan{Schema: resp.Schema, Raw: teamIterationCapacityTestRaw(t, teamIterationCapacityTestPlanModel(
		t,
		teamIterationCapacityTestMember{id: teamIterationCapacityTestAlice, activities: map[string]float64{"Development": 7.25}},
	))}
	uresp := resource.UpdateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Update(ctx, resource.UpdateRequest{Plan: plan}, &uresp)
	require.False(t, uresp.Diagnostics.HasError(), "%v", uresp.Diagnostics)
	assert.Equal(t, 7.25, teamIterationCapacityTestStateModel(t, uresp.State.Raw).TotalCapacityPerDay.ValueFloat64())
}

// A write that never shows up is an error with the resource recorded, so it is tainted and not leaked.
func TestTeamIterationCapacityResource_Create_TimesOutWhenTheWriteNeverShows(t *testing.T) {
	r, work := teamIterationCapacityTestNewResource(t)
	ctx := context.Background()
	resp, typ := teamIterationCapacityTestSchema(t)

	work.EXPECT().ReplaceCapacitiesWithIdentityRef(gomock.Any(), gomock.Any()).Return(&[]azwork.TeamMemberCapacityIdentityRef{}, nil)
	work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).Return(
		teamIterationCapacityTestAPI(0, 0, teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, nil)), nil,
	).MinTimes(2)

	plan := tfsdk.Plan{Schema: resp.Schema, Raw: teamIterationCapacityTestRaw(t, teamIterationCapacityTestPlanModel(
		t,
		teamIterationCapacityTestMember{id: teamIterationCapacityTestAlice, activities: map[string]float64{"Development": 3}},
	))}
	cresp := resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &cresp)
	require.True(t, cresp.Diagnostics.HasError())
	assert.Contains(t, cresp.Diagnostics.Errors()[0].Detail(), "did not show the written values")
}

func TestTeamIterationCapacityResource_Create_ReturnsTheWriteError(t *testing.T) {
	r, work := teamIterationCapacityTestNewResource(t)
	resp, typ := teamIterationCapacityTestSchema(t)
	work.EXPECT().ReplaceCapacitiesWithIdentityRef(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	plan := tfsdk.Plan{Schema: resp.Schema, Raw: teamIterationCapacityTestRaw(t, teamIterationCapacityTestPlanModel(
		t,
		teamIterationCapacityTestMember{id: teamIterationCapacityTestAlice, activities: map[string]float64{"Development": 3}},
	))}
	cresp := resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &cresp)
	require.True(t, cresp.Diagnostics.HasError())
	assert.Contains(t, cresp.Diagnostics.Errors()[0].Detail(), "boom")
	assert.True(t, cresp.State.Raw.IsNull(), "no state is recorded for a failed write")
}

// ── Read ──────────────────────────────────────────────────────────────────────

func teamIterationCapacityTestState(t *testing.T, members ...teamIterationCapacityTestMember) tfsdk.State {
	t.Helper()
	resp, _ := teamIterationCapacityTestSchema(t)
	m := teamIterationCapacityTestPlanModel(t, members...)
	m.ID = types.StringValue(teamIterationCapacityID(teamIterationCapacityTestProject, teamIterationCapacityTestTeam, teamIterationCapacityTestIteration))
	m.TotalCapacityPerDay = types.Float64Value(0)
	m.TotalDaysOff = types.Int64Value(0)
	state := tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(resp.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &m).HasError())
	return state
}

func TestTeamIterationCapacityResource_Read_KeepsListedEmptyMembersAndDropsUnlistedOnes(t *testing.T) {
	r, work := teamIterationCapacityTestNewResource(t)
	work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).Return(
		teamIterationCapacityTestAPI(
			3, 0,
			teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, map[string]float32{"Development": 3}),
			teamIterationCapacityTestAPIMember(teamIterationCapacityTestBob, nil),
			teamIterationCapacityTestAPIMember("77777777-7777-7777-7777-777777777777", nil),
		), nil,
	)

	state := teamIterationCapacityTestState(
		t,
		teamIterationCapacityTestMember{id: teamIterationCapacityTestAlice, activities: map[string]float64{"Development": 3}},
		teamIterationCapacityTestMember{id: teamIterationCapacityTestBob},
	)
	rresp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &rresp)
	require.False(t, rresp.Diagnostics.HasError(), "%v", rresp.Diagnostics)
	got := teamIterationCapacityTestStateModel(t, rresp.State.Raw)
	assert.Len(t, got.TeamMembers.Elements(), 2, "Bob is listed so he stays; the unlisted empty member is not state")
	assert.Equal(t, 3.0, got.TotalCapacityPerDay.ValueFloat64())
}

func TestTeamIterationCapacityResource_Read_PicksUpACapacityAddedOutsideTerraform(t *testing.T) {
	r, work := teamIterationCapacityTestNewResource(t)
	work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).Return(
		teamIterationCapacityTestAPI(
			5, 0,
			teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, map[string]float32{"Development": 3}),
			teamIterationCapacityTestAPIMember(teamIterationCapacityTestBob, map[string]float32{"Design": 2}),
		), nil,
	)
	state := teamIterationCapacityTestState(
		t,
		teamIterationCapacityTestMember{id: teamIterationCapacityTestAlice, activities: map[string]float64{"Development": 3}},
	)
	rresp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &rresp)
	require.False(t, rresp.Diagnostics.HasError(), "%v", rresp.Diagnostics)
	assert.Len(t, teamIterationCapacityTestStateModel(t, rresp.State.Raw).TeamMembers.Elements(), 2, "drift shows as a second member")
}

func TestTeamIterationCapacityResource_Read_RemovesWhenGone(t *testing.T) {
	for name, tc := range map[string]struct {
		got *azwork.TeamCapacity
		err error
	}{
		"404":        {err: teamIterationCapacityTestNotFound()},
		"empty body": {got: &azwork.TeamCapacity{}},
	} {
		t.Run(name, func(t *testing.T) {
			r, work := teamIterationCapacityTestNewResource(t)
			work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).Return(tc.got, tc.err)
			state := teamIterationCapacityTestState(t, teamIterationCapacityTestMember{id: teamIterationCapacityTestAlice})
			rresp := resource.ReadResponse{State: state}
			r.Read(context.Background(), resource.ReadRequest{State: state}, &rresp)
			require.False(t, rresp.Diagnostics.HasError(), "%v", rresp.Diagnostics)
			assert.True(t, rresp.State.Raw.IsNull())
		})
	}
}

func TestTeamIterationCapacityResource_Read_OtherErrorsAreReported(t *testing.T) {
	r, work := teamIterationCapacityTestNewResource(t)
	work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).Return(nil, errors.New("service down"))
	state := teamIterationCapacityTestState(t, teamIterationCapacityTestMember{id: teamIterationCapacityTestAlice})
	rresp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &rresp)
	require.True(t, rresp.Diagnostics.HasError())
	assert.False(t, rresp.State.Raw.IsNull(), "an error is not treated as gone")
}

// ── Delete ────────────────────────────────────────────────────────────────────

func TestTeamIterationCapacityResource_Delete_ResetsEveryMember(t *testing.T) {
	r, work := teamIterationCapacityTestNewResource(t)
	work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).Return(
		teamIterationCapacityTestAPI(
			5, 0,
			teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, map[string]float32{"Development": 3}),
			teamIterationCapacityTestAPIMember(teamIterationCapacityTestBob, map[string]float32{"Design": 2}),
		), nil,
	)
	work.EXPECT().ReplaceCapacitiesWithIdentityRef(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.ReplaceCapacitiesWithIdentityRefArgs) (*[]azwork.TeamMemberCapacityIdentityRef, error) {
			require.Len(t, *args.Capacities, 2)
			for _, c := range *args.Capacities {
				require.Len(t, *c.Activities, 1)
				assert.Nil(t, (*c.Activities)[0].Name)
				assert.Equal(t, float32(0), *(*c.Activities)[0].CapacityPerDay)
				assert.Empty(t, *c.DaysOff)
			}
			return args.Capacities, nil
		},
	)
	state := teamIterationCapacityTestState(t, teamIterationCapacityTestMember{id: teamIterationCapacityTestAlice, activities: map[string]float64{"Development": 3}})
	dresp := resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &dresp)
	require.False(t, dresp.Diagnostics.HasError(), "%v", dresp.Diagnostics)
}

func TestTeamIterationCapacityResource_Delete_AGoneIterationIsDone(t *testing.T) {
	r, work := teamIterationCapacityTestNewResource(t)
	work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).Return(nil, teamIterationCapacityTestNotFound())
	state := teamIterationCapacityTestState(t, teamIterationCapacityTestMember{id: teamIterationCapacityTestAlice})
	dresp := resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &dresp)
	require.False(t, dresp.Diagnostics.HasError(), "%v", dresp.Diagnostics)
}

func TestTeamIterationCapacityResource_Delete_ReportsAFailedReset(t *testing.T) {
	r, work := teamIterationCapacityTestNewResource(t)
	work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).Return(
		teamIterationCapacityTestAPI(0, 0, teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, nil)), nil,
	)
	work.EXPECT().ReplaceCapacitiesWithIdentityRef(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
	state := teamIterationCapacityTestState(t, teamIterationCapacityTestMember{id: teamIterationCapacityTestAlice})
	dresp := resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &dresp)
	require.True(t, dresp.Diagnostics.HasError())
}

// ── ImportState ───────────────────────────────────────────────────────────────

func TestTeamIterationCapacityResource_ImportState(t *testing.T) {
	r, _ := teamIterationCapacityTestNewResource(t)
	resp, typ := teamIterationCapacityTestSchema(t)

	valid := teamIterationCapacityTestProject + "/" + teamIterationCapacityTestTeam + "/" + teamIterationCapacityTestIteration
	iresp := resource.ImportStateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: valid}, &iresp)
	require.False(t, iresp.Diagnostics.HasError(), "%v", iresp.Diagnostics)
	got := teamIterationCapacityTestStateModelPartial(t, iresp.State)
	assert.Equal(t, valid, got.ID.ValueString())
	assert.Equal(t, teamIterationCapacityTestIteration, got.IterationID.ValueString())

	for _, bad := range []string{"", "a/b", valid + "/extra", "not-a-uuid/" + teamIterationCapacityTestTeam + "/" + teamIterationCapacityTestIteration} {
		iresp := resource.ImportStateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, &iresp)
		assert.True(t, iresp.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}

// teamIterationCapacityTestStateModelPartial reads the scalar attributes of an import state.
func teamIterationCapacityTestStateModelPartial(t *testing.T, state tfsdk.State) teamIterationCapacityModel {
	t.Helper()
	var m teamIterationCapacityModel
	ctx := context.Background()
	require.False(t, state.GetAttribute(ctx, path.Root("id"), &m.ID).HasError())
	require.False(t, state.GetAttribute(ctx, path.Root("iteration_id"), &m.IterationID).HasError())
	return m
}

// ── Validation ────────────────────────────────────────────────────────────────

func TestTeamIterationCapacityResource_ValidateConfig_RejectsADuplicateMember(t *testing.T) {
	r, _ := teamIterationCapacityTestNewResource(t)
	resp, _ := teamIterationCapacityTestSchema(t)

	validate := func(members ...teamIterationCapacityTestMember) resource.ValidateConfigResponse {
		cfg := teamIterationCapacityTestPlanModel(t, members...)
		cfg.ID = types.StringNull()
		cfg.TotalCapacityPerDay = types.Float64Null()
		cfg.TotalDaysOff = types.Int64Null()
		plan := tfsdk.Plan{Schema: resp.Schema, Raw: teamIterationCapacityTestRaw(t, cfg)}
		var out resource.ValidateConfigResponse
		r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: resp.Schema, Raw: plan.Raw}}, &out)
		return out
	}

	ok := validate(
		teamIterationCapacityTestMember{id: teamIterationCapacityTestAlice},
		teamIterationCapacityTestMember{id: teamIterationCapacityTestBob},
	)
	assert.False(t, ok.Diagnostics.HasError(), "%v", ok.Diagnostics)

	// The same member twice with different capacity: two distinct set elements, one member.
	twice := validate(
		teamIterationCapacityTestMember{id: teamIterationCapacityTestAlice, activities: map[string]float64{"Development": 1}},
		teamIterationCapacityTestMember{id: teamIterationCapacityTestAlice, activities: map[string]float64{"Design": 2}},
	)
	require.True(t, twice.Diagnostics.HasError())
	assert.Contains(t, twice.Diagnostics.Errors()[0].Detail(), "listed more than once")

	upper := validate(
		teamIterationCapacityTestMember{id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", activities: map[string]float64{"Development": 1}},
		teamIterationCapacityTestMember{id: "AAAAAAAA-AAAA-AAAA-AAAA-AAAAAAAAAAAA", activities: map[string]float64{"Development": 1}},
	)
	assert.True(t, upper.Diagnostics.HasError(), "member ids compare case-insensitively")
}

func TestTeamIterationCapacityValidators(t *testing.T) {
	ctx := context.Background()

	nonNegative := teamIterationCapacityNonNegativeValidator{}
	for hours, wantErr := range map[float64]bool{0: false, 6.5: false, -0.5: true} {
		var resp validator.Float64Response
		nonNegative.ValidateFloat64(ctx, validator.Float64Request{ConfigValue: types.Float64Value(hours)}, &resp)
		assert.Equal(t, wantErr, resp.Diagnostics.HasError(), "hours %v", hours)
	}
	var null validator.Float64Response
	nonNegative.ValidateFloat64(ctx, validator.Float64Request{ConfigValue: types.Float64Null()}, &null)
	assert.False(t, null.Diagnostics.HasError())

	ts := teamIterationCapacityTimestampValidator{}
	for value, wantErr := range map[string]bool{"2026-12-07T00:00:00Z": false, "2026-12-07T10:00:00+02:00": false, "2026-12-07": true, "tomorrow": true} {
		var resp validator.StringResponse
		ts.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
		assert.Equal(t, wantErr, resp.Diagnostics.HasError(), "timestamp %q", value)
	}
}

// ── Model helpers ─────────────────────────────────────────────────────────────

func TestTeamIterationCapacitySatisfied(t *testing.T) {
	want := []azwork.TeamMemberCapacityIdentityRef{
		teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, map[string]float32{"Development": 3}),
	}
	matching := teamIterationCapacityTestAPI(3, 0,
		teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, map[string]float32{"Development": 3}),
		teamIterationCapacityTestAPIMember(teamIterationCapacityTestBob, nil))
	assert.True(t, teamIterationCapacitySatisfied(want, matching))

	assert.False(t, teamIterationCapacitySatisfied(want, nil))
	assert.False(t, teamIterationCapacitySatisfied(want, &azwork.TeamCapacity{}))

	otherHours := teamIterationCapacityTestAPI(4, 0,
		teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, map[string]float32{"Development": 4}))
	assert.False(t, teamIterationCapacitySatisfied(want, otherHours), "stale hours")

	extra := teamIterationCapacityTestAPI(5, 0,
		teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, map[string]float32{"Development": 3}),
		teamIterationCapacityTestAPIMember(teamIterationCapacityTestBob, map[string]float32{"Design": 2}))
	assert.False(t, teamIterationCapacitySatisfied(want, extra), "an unlisted member still holds capacity: the replace has not landed")

	missing := teamIterationCapacityTestAPI(0, 0, teamIterationCapacityTestAPIMember(teamIterationCapacityTestBob, nil))
	assert.False(t, teamIterationCapacitySatisfied(want, missing))
}

func TestTeamIterationCapacityFlatten_KeepsTheTimestampTextTheModelWrote(t *testing.T) {
	// The model wrote an offset; the service answers in UTC for the same instants.
	model := teamIterationCapacityTestPlanModel(t, teamIterationCapacityTestMember{
		id: teamIterationCapacityTestAlice, daysOff: [][2]string{{"2026-12-07T02:00:00+02:00", "2026-12-08T02:00:00+02:00"}},
	})
	start, _ := time.Parse(time.RFC3339, "2026-12-07T00:00:00Z")
	end, _ := time.Parse(time.RFC3339, "2026-12-08T00:00:00Z")
	api := teamIterationCapacityTestAPI(0, 1,
		teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, nil, [2]time.Time{start, end}))

	diags := teamIterationCapacityFlatten(context.Background(), api, &model, false)
	require.False(t, diags.HasError(), "%v", diags)
	var members []teamIterationCapacityMemberModel
	require.False(t, model.TeamMembers.ElementsAs(context.Background(), &members, false).HasError())
	require.Len(t, members, 1)
	var off []teamIterationCapacityDayOffModel
	require.False(t, members[0].DaysOff.ElementsAs(context.Background(), &off, false).HasError())
	require.Len(t, off, 1)
	assert.Equal(t, "2026-12-07T02:00:00+02:00", off[0].Start.ValueString())
	assert.Equal(t, "2026-12-08T02:00:00+02:00", off[0].End.ValueString())
}

func TestTeamIterationCapacityFlatten_ReadsFloat32AsTheConfiguredDecimal(t *testing.T) {
	model := teamIterationCapacityTestPlanModel(t)
	api := teamIterationCapacityTestAPI(6.4, 0,
		teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, map[string]float32{"Development": 6.4}))
	require.False(t, teamIterationCapacityFlatten(context.Background(), api, &model, false).HasError())
	var members []teamIterationCapacityMemberModel
	require.False(t, model.TeamMembers.ElementsAs(context.Background(), &members, false).HasError())
	require.Len(t, members, 1)
	var acts []teamIterationCapacityActivityModel
	require.False(t, members[0].Activities.ElementsAs(context.Background(), &acts, false).HasError())
	require.Len(t, acts, 1)
	assert.Equal(t, 6.4, acts[0].CapacityPerDay.ValueFloat64())
}

// ── Data source ───────────────────────────────────────────────────────────────

func TestTeamIterationCapacityDataSource_Read_ListsEveryMemberWithTotals(t *testing.T) {
	ctrl := gomock.NewController(t)
	work := azdosdkmocks.NewMockWorkClient(ctrl)
	d := &TeamIterationCapacityDataSource{client: &client.AggregatedClient{WorkClient: work, Ctx: context.Background()}}
	work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).Return(
		teamIterationCapacityTestAPI(
			3, 0,
			teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, map[string]float32{"Development": 3}),
			teamIterationCapacityTestAPIMember(teamIterationCapacityTestBob, nil),
		), nil,
	)

	var sresp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	typ := sresp.Schema.Type().TerraformType(context.Background())
	cfg := tfsdk.Config{Schema: sresp.Schema, Raw: tftypes.NewValue(typ, map[string]tftypes.Value{
		"id":                     tftypes.NewValue(tftypes.String, nil),
		"project_id":             tftypes.NewValue(tftypes.String, teamIterationCapacityTestProject),
		"team_id":                tftypes.NewValue(tftypes.String, teamIterationCapacityTestTeam),
		"iteration_id":           tftypes.NewValue(tftypes.String, teamIterationCapacityTestIteration),
		"team_members":           tftypes.NewValue(typ.(tftypes.Object).AttributeTypes["team_members"], nil),
		"total_capacity_per_day": tftypes.NewValue(tftypes.Number, nil),
		"total_days_off":         tftypes.NewValue(tftypes.Number, nil),
	})}
	rresp := datasource.ReadResponse{State: tfsdk.State{Schema: sresp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, &rresp)
	require.False(t, rresp.Diagnostics.HasError(), "%v", rresp.Diagnostics)

	var total types.Float64
	require.False(t, rresp.State.GetAttribute(context.Background(), path.Root("total_capacity_per_day"), &total).HasError())
	assert.Equal(t, 3.0, total.ValueFloat64())
	var members types.Set
	require.False(t, rresp.State.GetAttribute(context.Background(), path.Root("team_members"), &members).HasError())
	assert.Len(t, members.Elements(), 2, "the data source lists every member, with or without capacity")
}

func TestTeamIterationCapacityDataSource_Read_ErrorsWhenGone(t *testing.T) {
	ctrl := gomock.NewController(t)
	work := azdosdkmocks.NewMockWorkClient(ctrl)
	d := &TeamIterationCapacityDataSource{client: &client.AggregatedClient{WorkClient: work, Ctx: context.Background()}}
	work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).Return(nil, teamIterationCapacityTestNotFound())

	var sresp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	typ := sresp.Schema.Type().TerraformType(context.Background())
	cfg := tfsdk.Config{Schema: sresp.Schema, Raw: tftypes.NewValue(typ, map[string]tftypes.Value{
		"id":                     tftypes.NewValue(tftypes.String, nil),
		"project_id":             tftypes.NewValue(tftypes.String, teamIterationCapacityTestProject),
		"team_id":                tftypes.NewValue(tftypes.String, teamIterationCapacityTestTeam),
		"iteration_id":           tftypes.NewValue(tftypes.String, teamIterationCapacityTestIteration),
		"team_members":           tftypes.NewValue(typ.(tftypes.Object).AttributeTypes["team_members"], nil),
		"total_capacity_per_day": tftypes.NewValue(tftypes.Number, nil),
		"total_days_off":         tftypes.NewValue(tftypes.Number, nil),
	})}
	rresp := datasource.ReadResponse{State: tfsdk.State{Schema: sresp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, &rresp)
	require.True(t, rresp.Diagnostics.HasError())
}
