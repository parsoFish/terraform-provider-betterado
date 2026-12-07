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
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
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
	teamMemberCapacityTestProject   = "22222222-2222-2222-2222-222222222222"
	teamMemberCapacityTestTeam      = "33333333-3333-3333-3333-333333333333"
	teamMemberCapacityTestIteration = "44444444-4444-4444-4444-444444444444"
	teamMemberCapacityTestMember    = "55555555-5555-5555-5555-555555555555"
)

func teamMemberCapacityTestSchema(t *testing.T) (resource.SchemaResponse, tftypes.Type) {
	t.Helper()
	ctx := context.Background()
	var resp resource.SchemaResponse
	NewTeamMemberCapacityResource().Schema(ctx, resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp, resp.Schema.Type().TerraformType(ctx)
}

// teamMemberCapacityTestNewResource returns a resource over a mocked work
// client and makes the stale-read poll fast.
func teamMemberCapacityTestNewResource(t *testing.T) (*TeamMemberCapacityResource, *azdosdkmocks.MockWorkClient) {
	t.Helper()
	interval, timeout := teamMemberCapacityPollInterval, teamMemberCapacityPollTimeout
	teamMemberCapacityPollInterval, teamMemberCapacityPollTimeout = time.Millisecond, 2*time.Second
	t.Cleanup(func() { teamMemberCapacityPollInterval, teamMemberCapacityPollTimeout = interval, timeout })

	ctrl := gomock.NewController(t)
	work := azdosdkmocks.NewMockWorkClient(ctrl)
	return &TeamMemberCapacityResource{client: &client.AggregatedClient{WorkClient: work, Ctx: context.Background()}}, work
}

func teamMemberCapacityTestActivities(t *testing.T, perDay map[string]float64) types.Set {
	t.Helper()
	if perDay == nil {
		return types.SetNull(types.ObjectType{AttrTypes: teamMemberCapacityActivityAttrTypes})
	}
	elems := []attr.Value{}
	for name, v := range perDay {
		obj, diags := types.ObjectValue(teamMemberCapacityActivityAttrTypes, map[string]attr.Value{
			"name": types.StringValue(name), "capacity_per_day": types.Float64Value(v),
		})
		require.False(t, diags.HasError(), "%v", diags)
		elems = append(elems, obj)
	}
	set, diags := types.SetValue(types.ObjectType{AttrTypes: teamMemberCapacityActivityAttrTypes}, elems)
	require.False(t, diags.HasError(), "%v", diags)
	return set
}

func teamMemberCapacityTestDaysOff(t *testing.T, ranges ...[2]string) types.Set {
	t.Helper()
	if len(ranges) == 0 {
		return types.SetNull(types.ObjectType{AttrTypes: teamMemberCapacityDayOffAttrTypes})
	}
	elems := []attr.Value{}
	for _, r := range ranges {
		obj, diags := types.ObjectValue(teamMemberCapacityDayOffAttrTypes, map[string]attr.Value{
			"start": types.StringValue(r[0]), "end": types.StringValue(r[1]),
		})
		require.False(t, diags.HasError(), "%v", diags)
		elems = append(elems, obj)
	}
	set, diags := types.SetValue(types.ObjectType{AttrTypes: teamMemberCapacityDayOffAttrTypes}, elems)
	require.False(t, diags.HasError(), "%v", diags)
	return set
}

// teamMemberCapacityTestPlanModel is the model Terraform plans for a capacity:
// the computed attributes are unknown.
func teamMemberCapacityTestPlanModel(activities types.Set, daysOff types.Set) teamMemberCapacityModel {
	return teamMemberCapacityModel{
		ID:           types.StringUnknown(),
		ProjectID:    types.StringValue(teamMemberCapacityTestProject),
		TeamID:       types.StringValue(teamMemberCapacityTestTeam),
		IterationID:  types.StringValue(teamMemberCapacityTestIteration),
		TeamMemberID: types.StringValue(teamMemberCapacityTestMember),
		Activities:   activities,
		DaysOff:      daysOff,
		TeamMember:   types.ObjectUnknown(teamMemberCapacityIdentityAttrTypes),
	}
}

func teamMemberCapacityTestRaw(t *testing.T, m teamMemberCapacityModel) tftypes.Value {
	t.Helper()
	resp, typ := teamMemberCapacityTestSchema(t)
	plan := tfsdk.Plan{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func teamMemberCapacityTestStateModel(t *testing.T, raw tftypes.Value) teamMemberCapacityModel {
	t.Helper()
	resp, _ := teamMemberCapacityTestSchema(t)
	state := tfsdk.State{Schema: resp.Schema, Raw: raw}
	var m teamMemberCapacityModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	return m
}

// teamMemberCapacityTestAPI is a capacity as the service returns it.
func teamMemberCapacityTestAPI(activities map[string]float32, daysOff ...[2]time.Time) *azwork.TeamMemberCapacityIdentityRef {
	acts := []azwork.Activity{}
	for name, v := range activities {
		acts = append(acts, azwork.Activity{Name: converter.String(name), CapacityPerDay: teamMemberCapacityTestFloat32(v)})
	}
	off := []azwork.DateRange{}
	for _, r := range daysOff {
		off = append(off, azwork.DateRange{Start: &azuredevops.Time{Time: r[0]}, End: &azuredevops.Time{Time: r[1]}})
	}
	return &azwork.TeamMemberCapacityIdentityRef{
		Activities: &acts,
		DaysOff:    &off,
		TeamMember: &webapi.IdentityRef{
			Id:          converter.String(teamMemberCapacityTestMember),
			DisplayName: converter.String("Fabrikam Admin"),
			Descriptor:  converter.String("aad.RmFicmlrYW0"),
		},
	}
}

// teamMemberCapacityTestAssertNoActivities asserts the activities of a patch
// are the service's spelling of none: the API rejects an empty list.
func teamMemberCapacityTestAssertNoActivities(t *testing.T, got []azwork.Activity) {
	t.Helper()
	require.Len(t, got, 1, "an empty activities list is rejected by the service")
	assert.Nil(t, got[0].Name)
	require.NotNil(t, got[0].CapacityPerDay)
	assert.Equal(t, float32(0), *got[0].CapacityPerDay)
}

func teamMemberCapacityTestFloat32(v float32) *float32 { return &v }

func teamMemberCapacityTestWrapped(status int, message, typeKey string) error {
	return azuredevops.WrappedError{StatusCode: converter.Int(status), Message: converter.String(message), TypeKey: converter.String(typeKey)}
}

func teamMemberCapacityTestNotSet() error {
	return teamMemberCapacityTestWrapped(http.StatusBadRequest,
		"VS403439: There is no capacity set for the user in the iteration", "CapacityNotSetException")
}

// ── Create / Update ───────────────────────────────────────────────────────────

func TestTeamMemberCapacityResource_Create_SendsPatchAndBuildsStateFromTheResponse(t *testing.T) {
	r, work := teamMemberCapacityTestNewResource(t)
	ctx := context.Background()
	resp, typ := teamMemberCapacityTestSchema(t)

	dayOff := [2]string{"2026-12-07T00:00:00Z", "2026-12-08T00:00:00Z"}
	start, _ := time.Parse(time.RFC3339, dayOff[0])
	end, _ := time.Parse(time.RFC3339, dayOff[1])
	work.EXPECT().UpdateCapacityWithIdentityRef(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdateCapacityWithIdentityRefArgs) (*azwork.TeamMemberCapacityIdentityRef, error) {
			assert.Equal(t, teamMemberCapacityTestProject, *args.Project)
			assert.Equal(t, teamMemberCapacityTestTeam, *args.Team)
			assert.Equal(t, teamMemberCapacityTestIteration, args.IterationId.String())
			assert.Equal(t, teamMemberCapacityTestMember, args.TeamMemberId.String())
			require.Len(t, *args.Patch.Activities, 1)
			assert.Equal(t, "Testing", *(*args.Patch.Activities)[0].Name)
			assert.Equal(t, float32(6.4), *(*args.Patch.Activities)[0].CapacityPerDay)
			require.Len(t, *args.Patch.DaysOff, 1)
			assert.True(t, start.Equal((*args.Patch.DaysOff)[0].Start.Time))
			return teamMemberCapacityTestAPI(map[string]float32{"Testing": 6.4}, [2]time.Time{start, end}), nil
		},
	)

	plan := tfsdk.Plan{Schema: resp.Schema, Raw: teamMemberCapacityTestRaw(t, teamMemberCapacityTestPlanModel(
		teamMemberCapacityTestActivities(t, map[string]float64{"Testing": 6.4}),
		teamMemberCapacityTestDaysOff(t, dayOff),
	))}
	cresp := resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &cresp)
	require.False(t, cresp.Diagnostics.HasError(), "%v", cresp.Diagnostics)

	got := teamMemberCapacityTestStateModel(t, cresp.State.Raw)
	assert.Equal(t, teamMemberCapacityTestProject+"/"+teamMemberCapacityTestTeam+"/"+teamMemberCapacityTestIteration+"/"+teamMemberCapacityTestMember, got.ID.ValueString())
	assert.Equal(t, types.StringValue(teamMemberCapacityTestMember), got.TeamMember.Attributes()["id"])
	assert.Equal(t, types.StringValue("Fabrikam Admin"), got.TeamMember.Attributes()["display_name"])
	assert.Equal(t, types.StringValue("aad.RmFicmlrYW0"), got.TeamMember.Attributes()["descriptor"])
	assert.Equal(t, types.BoolValue(false), got.TeamMember.Attributes()["is_deleted_in_origin"])
	assert.True(t, got.Activities.Equal(teamMemberCapacityTestActivities(t, map[string]float64{"Testing": 6.4})), "activities %v", got.Activities)
	assert.True(t, got.DaysOff.Equal(teamMemberCapacityTestDaysOff(t, dayOff)), "days off %v", got.DaysOff)
}

// A write that the next read does not show yet must not become state until the
// read shows it: the service is eventually consistent after a write.
func TestTeamMemberCapacityResource_Update_PollsPastAStaleRead(t *testing.T) {
	r, work := teamMemberCapacityTestNewResource(t)
	ctx := context.Background()
	resp, _ := teamMemberCapacityTestSchema(t)

	// The write's response and the first reads still show the old capacity,
	// one read answers "not set", the next shows the new capacity.
	stale := teamMemberCapacityTestAPI(map[string]float32{"Development": 4})
	fresh := teamMemberCapacityTestAPI(map[string]float32{"Development": 7.5})
	work.EXPECT().UpdateCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(stale, nil)
	gomock.InOrder(
		work.EXPECT().GetCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(stale, nil),
		work.EXPECT().GetCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(nil, teamMemberCapacityTestNotSet()),
		work.EXPECT().GetCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(fresh, nil),
	)

	planModel := teamMemberCapacityTestPlanModel(teamMemberCapacityTestActivities(t, map[string]float64{"Development": 7.5}), teamMemberCapacityTestDaysOff(t))
	plan := tfsdk.Plan{Schema: resp.Schema, Raw: teamMemberCapacityTestRaw(t, planModel)}
	uresp := resource.UpdateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: plan.Raw}}
	r.Update(ctx, resource.UpdateRequest{Plan: plan}, &uresp)
	require.False(t, uresp.Diagnostics.HasError(), "%v", uresp.Diagnostics)

	got := teamMemberCapacityTestStateModel(t, uresp.State.Raw)
	assert.True(t, got.Activities.Equal(teamMemberCapacityTestActivities(t, map[string]float64{"Development": 7.5})), "activities %v", got.Activities)
}

func TestTeamMemberCapacityResource_Create_TimesOutWhenTheReadNeverShowsTheWrite(t *testing.T) {
	r, work := teamMemberCapacityTestNewResource(t)
	teamMemberCapacityPollTimeout = 30 * time.Millisecond
	ctx := context.Background()
	resp, typ := teamMemberCapacityTestSchema(t)

	stale := teamMemberCapacityTestAPI(map[string]float32{"Development": 4})
	work.EXPECT().UpdateCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(stale, nil)
	work.EXPECT().GetCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(stale, nil).AnyTimes()

	planModel := teamMemberCapacityTestPlanModel(teamMemberCapacityTestActivities(t, map[string]float64{"Development": 7.5}), teamMemberCapacityTestDaysOff(t))
	plan := tfsdk.Plan{Schema: resp.Schema, Raw: teamMemberCapacityTestRaw(t, planModel)}
	cresp := resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &cresp)
	require.True(t, cresp.Diagnostics.HasError())
	assert.Contains(t, cresp.Diagnostics.Errors()[0].Detail(), "did not show the written values")
}

func TestTeamMemberCapacityResource_Create_WriteErrorIsReported(t *testing.T) {
	r, work := teamMemberCapacityTestNewResource(t)
	ctx := context.Background()
	resp, typ := teamMemberCapacityTestSchema(t)

	work.EXPECT().UpdateCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	plan := tfsdk.Plan{Schema: resp.Schema, Raw: teamMemberCapacityTestRaw(t, teamMemberCapacityTestPlanModel(
		teamMemberCapacityTestActivities(t, map[string]float64{"Development": 7.5}), teamMemberCapacityTestDaysOff(t),
	))}
	cresp := resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &cresp)
	require.True(t, cresp.Diagnostics.HasError())
	assert.Contains(t, cresp.Diagnostics.Errors()[0].Detail(), "boom")
}

// An empty configuration (no activities, no days off) is written as empty
// lists, which is how the API clears a capacity.
func TestTeamMemberCapacityResource_Create_EmptyConfigurationSendsEmptyLists(t *testing.T) {
	r, work := teamMemberCapacityTestNewResource(t)
	ctx := context.Background()
	resp, typ := teamMemberCapacityTestSchema(t)

	work.EXPECT().UpdateCapacityWithIdentityRef(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdateCapacityWithIdentityRefArgs) (*azwork.TeamMemberCapacityIdentityRef, error) {
			require.NotNil(t, args.Patch.Activities)
			require.NotNil(t, args.Patch.DaysOff)
			teamMemberCapacityTestAssertNoActivities(t, *args.Patch.Activities)
			assert.Empty(t, *args.Patch.DaysOff)
			return teamMemberCapacityTestAPI(nil), nil
		},
	)
	plan := tfsdk.Plan{Schema: resp.Schema, Raw: teamMemberCapacityTestRaw(t, teamMemberCapacityTestPlanModel(
		teamMemberCapacityTestActivities(t, nil), teamMemberCapacityTestDaysOff(t),
	))}
	cresp := resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &cresp)
	require.False(t, cresp.Diagnostics.HasError(), "%v", cresp.Diagnostics)
	got := teamMemberCapacityTestStateModel(t, cresp.State.Raw)
	assert.True(t, got.Activities.IsNull())
	assert.True(t, got.DaysOff.IsNull())
}

func TestTeamMemberCapacityResource_Create_RejectsAnInvalidDayOff(t *testing.T) {
	r, _ := teamMemberCapacityTestNewResource(t)
	ctx := context.Background()
	resp, typ := teamMemberCapacityTestSchema(t)

	plan := tfsdk.Plan{Schema: resp.Schema, Raw: teamMemberCapacityTestRaw(t, teamMemberCapacityTestPlanModel(
		teamMemberCapacityTestActivities(t, nil), teamMemberCapacityTestDaysOff(t, [2]string{"yesterday", "2026-12-08T00:00:00Z"}),
	))}
	cresp := resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &cresp)
	require.True(t, cresp.Diagnostics.HasError())
}

// ── Read ──────────────────────────────────────────────────────────────────────

func teamMemberCapacityTestState(t *testing.T) tfsdk.State {
	t.Helper()
	resp, _ := teamMemberCapacityTestSchema(t)
	m := teamMemberCapacityTestPlanModel(teamMemberCapacityTestActivities(t, nil), teamMemberCapacityTestDaysOff(t))
	m.ID = types.StringValue("id")
	m.TeamMember = types.ObjectNull(teamMemberCapacityIdentityAttrTypes)
	return tfsdk.State{Schema: resp.Schema, Raw: teamMemberCapacityTestRaw(t, m)}
}

func TestTeamMemberCapacityResource_Read(t *testing.T) {
	ctx := context.Background()
	t.Run("a capacity that is set becomes state", func(t *testing.T) {
		r, work := teamMemberCapacityTestNewResource(t)
		work.EXPECT().GetCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(
			teamMemberCapacityTestAPI(map[string]float32{"Design": 3.5, "Testing": 2}), nil,
		)
		resp := resource.ReadResponse{State: teamMemberCapacityTestState(t)}
		r.Read(ctx, resource.ReadRequest{State: teamMemberCapacityTestState(t)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		got := teamMemberCapacityTestStateModel(t, resp.State.Raw)
		assert.True(t, got.Activities.Equal(teamMemberCapacityTestActivities(t, map[string]float64{"Design": 3.5, "Testing": 2})))
	})
	t.Run("no capacity set removes the resource", func(t *testing.T) {
		r, work := teamMemberCapacityTestNewResource(t)
		work.EXPECT().GetCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(nil, teamMemberCapacityTestNotSet())
		resp := resource.ReadResponse{State: teamMemberCapacityTestState(t)}
		r.Read(ctx, resource.ReadRequest{State: teamMemberCapacityTestState(t)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull(), "the resource is removed from state")
	})
	t.Run("a 404 removes the resource", func(t *testing.T) {
		r, work := teamMemberCapacityTestNewResource(t)
		work.EXPECT().GetCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(nil, teamMemberCapacityTestWrapped(http.StatusNotFound, "gone", ""))
		resp := resource.ReadResponse{State: teamMemberCapacityTestState(t)}
		r.Read(ctx, resource.ReadRequest{State: teamMemberCapacityTestState(t)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("an empty body removes the resource", func(t *testing.T) {
		r, work := teamMemberCapacityTestNewResource(t)
		work.EXPECT().GetCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(&azwork.TeamMemberCapacityIdentityRef{}, nil)
		resp := resource.ReadResponse{State: teamMemberCapacityTestState(t)}
		r.Read(ctx, resource.ReadRequest{State: teamMemberCapacityTestState(t)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("any other error is returned, never treated as gone", func(t *testing.T) {
		for name, err := range map[string]error{
			"500":                 teamMemberCapacityTestWrapped(http.StatusInternalServerError, "server error", ""),
			"403":                 teamMemberCapacityTestWrapped(http.StatusForbidden, "forbidden", ""),
			"another 400":         teamMemberCapacityTestWrapped(http.StatusBadRequest, "VS403000: other", "ArgumentException"),
			"a plain Go error":    errors.New("network down"),
			"an unrelated 400 ok": teamMemberCapacityTestWrapped(http.StatusBadRequest, "bad request", ""),
		} {
			r, work := teamMemberCapacityTestNewResource(t)
			work.EXPECT().GetCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(nil, err)
			resp := resource.ReadResponse{State: teamMemberCapacityTestState(t)}
			r.Read(ctx, resource.ReadRequest{State: teamMemberCapacityTestState(t)}, &resp)
			assert.True(t, resp.Diagnostics.HasError(), name)
			assert.False(t, resp.State.Raw.IsNull(), name)
		}
	})
}

// ── Delete ────────────────────────────────────────────────────────────────────

func TestTeamMemberCapacityResource_Delete(t *testing.T) {
	ctx := context.Background()
	t.Run("resets activities and days off to empty", func(t *testing.T) {
		r, work := teamMemberCapacityTestNewResource(t)
		work.EXPECT().UpdateCapacityWithIdentityRef(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args azwork.UpdateCapacityWithIdentityRefArgs) (*azwork.TeamMemberCapacityIdentityRef, error) {
				require.NotNil(t, args.Patch.Activities)
				require.NotNil(t, args.Patch.DaysOff)
				teamMemberCapacityTestAssertNoActivities(t, *args.Patch.Activities)
				assert.Empty(t, *args.Patch.DaysOff)
				return teamMemberCapacityTestAPI(nil), nil
			},
		)
		var resp resource.DeleteResponse
		r.Delete(ctx, resource.DeleteRequest{State: teamMemberCapacityTestState(t)}, &resp)
		assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
	t.Run("a capacity already gone is not an error", func(t *testing.T) {
		r, work := teamMemberCapacityTestNewResource(t)
		work.EXPECT().UpdateCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(nil, teamMemberCapacityTestNotSet())
		var resp resource.DeleteResponse
		r.Delete(ctx, resource.DeleteRequest{State: teamMemberCapacityTestState(t)}, &resp)
		assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
	t.Run("any other error is returned", func(t *testing.T) {
		r, work := teamMemberCapacityTestNewResource(t)
		work.EXPECT().UpdateCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(nil, teamMemberCapacityTestWrapped(http.StatusForbidden, "forbidden", ""))
		var resp resource.DeleteResponse
		r.Delete(ctx, resource.DeleteRequest{State: teamMemberCapacityTestState(t)}, &resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

// ── Import ────────────────────────────────────────────────────────────────────

func TestTeamMemberCapacityResource_ImportState(t *testing.T) {
	ctx := context.Background()
	r, _ := teamMemberCapacityTestNewResource(t)
	schemaResp, typ := teamMemberCapacityTestSchema(t)

	valid := teamMemberCapacityTestProject + "/" + teamMemberCapacityTestTeam + "/" + teamMemberCapacityTestIteration + "/" + teamMemberCapacityTestMember
	resp := resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.ImportState(ctx, resource.ImportStateRequest{ID: valid}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := teamMemberCapacityTestStateModel(t, resp.State.Raw)
	assert.Equal(t, valid, got.ID.ValueString())
	assert.Equal(t, teamMemberCapacityTestProject, got.ProjectID.ValueString())
	assert.Equal(t, teamMemberCapacityTestTeam, got.TeamID.ValueString())
	assert.Equal(t, teamMemberCapacityTestIteration, got.IterationID.ValueString())
	assert.Equal(t, teamMemberCapacityTestMember, got.TeamMemberID.ValueString())

	for _, bad := range []string{"", "a/b/c", valid + "/extra", "p/" + teamMemberCapacityTestTeam + "/" + teamMemberCapacityTestIteration + "/" + teamMemberCapacityTestMember, teamMemberCapacityTestProject + "/" + teamMemberCapacityTestTeam + "/" + teamMemberCapacityTestIteration + "/" + "not-a-uuid"} {
		resp := resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
		r.ImportState(ctx, resource.ImportStateRequest{ID: bad}, &resp)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}

// ── Flatten ───────────────────────────────────────────────────────────────────

func TestTeamMemberCapacityFlatten_KeepsConfiguredTimestampSpelling(t *testing.T) {
	ctx := context.Background()
	// The service answers in UTC; the configuration spelled the same instants
	// with an offset.
	configured := [2]string{"2026-12-07T10:00:00+10:00", "2026-12-08T10:00:00+10:00"}
	start, _ := time.Parse(time.RFC3339, "2026-12-07T00:00:00Z")
	end, _ := time.Parse(time.RFC3339, "2026-12-08T00:00:00Z")

	m := teamMemberCapacityTestPlanModel(teamMemberCapacityTestActivities(t, nil), teamMemberCapacityTestDaysOff(t, configured))
	diags := teamMemberCapacityFlatten(ctx, teamMemberCapacityTestAPI(nil, [2]time.Time{start, end}), &m)
	require.False(t, diags.HasError(), "%v", diags)
	assert.True(t, m.DaysOff.Equal(teamMemberCapacityTestDaysOff(t, configured)), "days off %v", m.DaysOff)

	// With nothing configured (import) the instants are written in UTC.
	m = teamMemberCapacityTestPlanModel(teamMemberCapacityTestActivities(t, nil), teamMemberCapacityTestDaysOff(t))
	diags = teamMemberCapacityFlatten(ctx, teamMemberCapacityTestAPI(nil, [2]time.Time{start, end}), &m)
	require.False(t, diags.HasError(), "%v", diags)
	assert.True(t, m.DaysOff.Equal(teamMemberCapacityTestDaysOff(t, [2]string{"2026-12-07T00:00:00Z", "2026-12-08T00:00:00Z"})), "days off %v", m.DaysOff)
}

func TestTeamMemberCapacityFloat_RoundTripsFloat32(t *testing.T) {
	for _, v := range []float64{0, 0.5, 6.4, 7.5, 7.25, 12.1} {
		assert.Equal(t, v, teamMemberCapacityFloat(float32(v)))
	}
}

func TestTeamMemberCapacitySatisfied(t *testing.T) {
	d1, _ := time.Parse(time.RFC3339, "2026-12-07T00:00:00Z")
	d2, _ := time.Parse(time.RFC3339, "2026-12-08T00:00:00Z")
	want := teamMemberCapacityWanted{activities: map[string]float64{"Development": 7.5}, daysOff: []teamMemberCapacityRange{{d1, d2}}}
	assert.True(t, teamMemberCapacitySatisfied(want, teamMemberCapacityTestAPI(map[string]float32{"Development": 7.5}, [2]time.Time{d1, d2})))
	assert.False(t, teamMemberCapacitySatisfied(want, teamMemberCapacityTestAPI(map[string]float32{"Development": 7})), "other hours")
	assert.False(t, teamMemberCapacitySatisfied(want, teamMemberCapacityTestAPI(map[string]float32{"Development": 7.5})), "missing day off")
	assert.False(t, teamMemberCapacitySatisfied(want, teamMemberCapacityTestAPI(map[string]float32{"Testing": 7.5}, [2]time.Time{d1, d2})), "other activity")
	assert.False(t, teamMemberCapacitySatisfied(want, nil))
	assert.False(t, teamMemberCapacitySatisfied(want, &azwork.TeamMemberCapacityIdentityRef{}), "no identity: the empty body of a gone capacity")
}

// ── Schema ────────────────────────────────────────────────────────────────────

func TestTeamMemberCapacitySchemas_Validate(t *testing.T) {
	ctx := context.Background()
	resp, _ := teamMemberCapacityTestSchema(t)
	assert.False(t, resp.Schema.ValidateImplementation(ctx).HasError())
	var dsResp datasource.SchemaResponse
	NewTeamMemberCapacityDataSource().Schema(ctx, datasource.SchemaRequest{}, &dsResp)
	assert.False(t, dsResp.Schema.ValidateImplementation(ctx).HasError())

	for _, name := range []string{"project_id", "team_id", "iteration_id", "team_member_id"} {
		assert.True(t, resp.Schema.Attributes[name].IsRequired(), name)
	}
	for _, name := range []string{"id", "team_member"} {
		assert.True(t, resp.Schema.Attributes[name].IsComputed(), name)
	}
}

func TestTeamMemberCapacitySchema_Validators(t *testing.T) {
	ctx := context.Background()
	resp, _ := teamMemberCapacityTestSchema(t)

	// Timestamps: RFC 3339 only.
	for value, valid := range map[string]bool{
		"2026-12-07T00:00:00Z": true, "2026-12-07T10:00:00+10:00": true,
		"2026-12-07": false, "yesterday": false, "": false,
	} {
		var out validator.StringResponse
		teamMemberCapacityTimestampValidator{}.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(value)}, &out)
		assert.Equal(t, valid, !out.Diagnostics.HasError(), "timestamp %q", value)
	}

	// Identifiers: UUIDs only.
	idAttr, ok := resp.Schema.Attributes["team_member_id"].(schema.StringAttribute)
	require.True(t, ok)
	for value, valid := range map[string]bool{teamMemberCapacityTestMember: true, "not-a-uuid": false, "": false} {
		var out validator.StringResponse
		for _, v := range idAttr.Validators {
			v.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(value)}, &out)
		}
		assert.Equal(t, valid, !out.Diagnostics.HasError(), "id %q", value)
	}

	// Activities: a name, and no negative hours.
	acts, ok := resp.Schema.Attributes["activities"].(schema.SetNestedAttribute)
	require.True(t, ok)
	hours, ok := acts.NestedObject.Attributes["capacity_per_day"].(schema.Float64Attribute)
	require.True(t, ok)
	for value, valid := range map[float64]bool{0: true, 7.5: true, -1: false} {
		var out validator.Float64Response
		for _, v := range hours.Validators {
			v.ValidateFloat64(ctx, validator.Float64Request{ConfigValue: types.Float64Value(value)}, &out)
		}
		assert.Equal(t, valid, !out.Diagnostics.HasError(), "hours %v", value)
	}
	name, ok := acts.NestedObject.Attributes["name"].(schema.StringAttribute)
	require.True(t, ok)
	var out validator.StringResponse
	for _, v := range name.Validators {
		v.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue("")}, &out)
	}
	assert.True(t, out.Diagnostics.HasError(), "an empty activity name is rejected")
}

// ── Data source ───────────────────────────────────────────────────────────────

func teamMemberCapacityTestDataSource(t *testing.T) (*TeamMemberCapacityDataSource, *azdosdkmocks.MockWorkClient, datasource.SchemaResponse, tftypes.Type) {
	t.Helper()
	ctrl := gomock.NewController(t)
	work := azdosdkmocks.NewMockWorkClient(ctrl)
	d := &TeamMemberCapacityDataSource{client: &client.AggregatedClient{WorkClient: work, Ctx: context.Background()}}
	var resp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return d, work, resp, resp.Schema.Type().TerraformType(context.Background())
}

func teamMemberCapacityTestDSConfig(t *testing.T, resp datasource.SchemaResponse) tfsdk.Config {
	t.Helper()
	m := teamMemberCapacityTestPlanModel(types.SetUnknown(types.ObjectType{AttrTypes: teamMemberCapacityActivityAttrTypes}),
		types.SetUnknown(types.ObjectType{AttrTypes: teamMemberCapacityDayOffAttrTypes}))
	raw := tftypes.NewValue(resp.Schema.Type().TerraformType(context.Background()), nil)
	cfg := tfsdk.Config{Schema: resp.Schema, Raw: raw}
	state := tfsdk.State{Schema: resp.Schema, Raw: raw}
	require.False(t, state.Set(context.Background(), &m).HasError())
	cfg.Raw = state.Raw
	return cfg
}

func TestTeamMemberCapacityDataSource_Read(t *testing.T) {
	ctx := context.Background()
	t.Run("reads the capacity", func(t *testing.T) {
		d, work, schemaResp, typ := teamMemberCapacityTestDataSource(t)
		work.EXPECT().GetCapacityWithIdentityRef(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args azwork.GetCapacityWithIdentityRefArgs) (*azwork.TeamMemberCapacityIdentityRef, error) {
				assert.Equal(t, teamMemberCapacityTestMember, args.TeamMemberId.String())
				assert.Equal(t, teamMemberCapacityTestIteration, args.IterationId.String())
				return teamMemberCapacityTestAPI(map[string]float32{"Development": 7.5}), nil
			},
		)
		resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
		d.Read(ctx, datasource.ReadRequest{Config: teamMemberCapacityTestDSConfig(t, schemaResp)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got teamMemberCapacityModel
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.True(t, got.Activities.Equal(teamMemberCapacityTestActivities(t, map[string]float64{"Development": 7.5})))
		assert.Equal(t, types.StringValue("Fabrikam Admin"), got.TeamMember.Attributes()["display_name"])
	})
	t.Run("no capacity set is an error", func(t *testing.T) {
		d, work, schemaResp, typ := teamMemberCapacityTestDataSource(t)
		work.EXPECT().GetCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(nil, teamMemberCapacityTestNotSet())
		resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
		d.Read(ctx, datasource.ReadRequest{Config: teamMemberCapacityTestDSConfig(t, schemaResp)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
	})
	t.Run("another error is returned", func(t *testing.T) {
		d, work, schemaResp, typ := teamMemberCapacityTestDataSource(t)
		work.EXPECT().GetCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(nil, errors.New("network down"))
		resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
		d.Read(ctx, datasource.ReadRequest{Config: teamMemberCapacityTestDSConfig(t, schemaResp)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "network down")
	})
}
