//go:build all || core

package core

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var teamMembersFastConverge = teamConvergeConfig{timeout: time.Second, interval: time.Millisecond, stableReads: 2}

// teamMembersFake is the membership the service reports: reported[i] is what
// the i-th read returns, and the last entry repeats. It records the writes.
type teamMembersFake struct {
	reported [][]string
	reads    int
	added    []string
	removed  []string
}

func (f *teamMembersFake) current() []string {
	i := min(f.reads, len(f.reported)-1)
	f.reads++
	return f.reported[i]
}

func teamMembersLegacy(subject string) string { return "legacy:" + subject }

func teamMembersIdentityID(subject string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(subject))
}

type teamMembersHarness struct {
	res    *TeamMembersResource
	core   *azdosdkmocks.MockCoreClient
	fake   *teamMembersFake
	team   adocore.WebApiTeam
	schema resource.SchemaResponse
}

func newTeamMembersHarness(t *testing.T, reported ...[]string) *teamMembersHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	coreMock := azdosdkmocks.NewMockCoreClient(ctrl)
	idMock := azdosdkmocks.NewMockIdentityClient(ctrl)
	fake := &teamMembersFake{reported: reported}
	if len(reported) == 0 {
		fake.reported = [][]string{{}}
	}

	idMock.EXPECT().ReadMembers(gomock.Any(), gomock.Any()).DoAndReturn(func(context.Context, identity.ReadMembersArgs) (*[]string, error) {
		legacy := []string{}
		for _, s := range fake.current() {
			legacy = append(legacy, teamMembersLegacy(s))
		}
		return &legacy, nil
	}).AnyTimes()
	idMock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a identity.ReadIdentitiesArgs) (*[]identity.Identity, error) {
		out := []identity.Identity{}
		switch {
		case a.Descriptors != nil:
			for _, d := range strings.Split(*a.Descriptors, ",") {
				subject := strings.TrimPrefix(d, "legacy:")
				out = append(out, identity.Identity{SubjectDescriptor: converter.String(subject)})
			}
		case a.SubjectDescriptors != nil:
			for _, s := range strings.Split(*a.SubjectDescriptors, ",") {
				id := teamMembersIdentityID(s)
				out = append(out, identity.Identity{Id: &id, SubjectDescriptor: converter.String(s)})
			}
		}
		return &out, nil
	}).AnyTimes()
	idMock.EXPECT().AddMember(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a identity.AddMemberArgs) (*bool, error) {
		fake.added = append(fake.added, *a.MemberId)
		return converter.Bool(true), nil
	}).AnyTimes()
	idMock.EXPECT().RemoveMember(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a identity.RemoveMemberArgs) (*bool, error) {
		fake.removed = append(fake.removed, *a.MemberId)
		return converter.Bool(true), nil
	}).AnyTimes()

	projectID, teamID := uuid.New(), uuid.New()
	h := &teamMembersHarness{
		res: &TeamMembersResource{
			client:   &client.AggregatedClient{CoreClient: coreMock, IdentityClient: idMock, Ctx: context.Background()},
			converge: teamMembersFastConverge,
		},
		core: coreMock,
		fake: fake,
		team: adocore.WebApiTeam{Id: &teamID, ProjectId: &projectID, Name: converter.String("team")},
	}
	h.res.Schema(context.Background(), resource.SchemaRequest{}, &h.schema)
	return h
}

func (h *teamMembersHarness) expectTeam() {
	h.core.EXPECT().GetTeam(gomock.Any(), gomock.Any()).Return(&h.team, nil).AnyTimes()
}

func (h *teamMembersHarness) model(mode string, members ...string) teamMembersModel {
	set, _ := types.SetValueFrom(context.Background(), types.StringType, members)
	return teamMembersModel{
		ID:        types.StringValue(h.team.ProjectId.String() + "/" + h.team.Id.String()),
		ProjectID: types.StringValue(h.team.ProjectId.String()),
		TeamID:    types.StringValue(h.team.Id.String()),
		Mode:      types.StringValue(mode),
		Members:   set,
	}
}

func (h *teamMembersHarness) state(t *testing.T, m teamMembersModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func (h *teamMembersHarness) plan(t *testing.T, m teamMembersModel) tfsdk.Plan {
	t.Helper()
	pl := tfsdk.Plan{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, pl.Set(context.Background(), &m).HasError())
	return pl
}

func teamMembersStateMembers(t *testing.T, st tfsdk.State) []string {
	t.Helper()
	var m teamMembersModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	var out []string
	require.False(t, m.Members.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func teamMembersNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound), Message: converter.String("not found")}
}

// core-085: a managed member removed outside Terraform must be dropped from
// state so the plan re-adds it, in add mode as well as in overwrite mode.
func TestTeamMembersRead_AddModeDetectsAMemberRemovedOutsideTerraform(t *testing.T) {
	t.Parallel()
	h := newTeamMembersHarness(t, []string{"a", "unmanaged"})
	h.expectTeam()
	st := h.state(t, h.model("add", "a", "b"))
	resp := &resource.ReadResponse{State: st}

	h.res.Read(context.Background(), resource.ReadRequest{State: st}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"a"}, teamMembersStateMembers(t, resp.State), "b is gone from the service and an unmanaged member is not adopted")
}

func TestTeamMembersRead_AddModeKeepsManagedMembersTheServiceReports(t *testing.T) {
	t.Parallel()
	h := newTeamMembersHarness(t, []string{"a", "b", "unmanaged"})
	h.expectTeam()
	st := h.state(t, h.model("add", "a", "b"))
	resp := &resource.ReadResponse{State: st}

	h.res.Read(context.Background(), resource.ReadRequest{State: st}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"a", "b"}, teamMembersStateMembers(t, resp.State))
}

func TestTeamMembersRead_AddModeWithEveryManagedMemberGoneIsAnEmptySet(t *testing.T) {
	t.Parallel()
	h := newTeamMembersHarness(t, []string{"unmanaged"})
	h.expectTeam()
	st := h.state(t, h.model("add", "a"))
	resp := &resource.ReadResponse{State: st}

	h.res.Read(context.Background(), resource.ReadRequest{State: st}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var m teamMembersModel
	require.False(t, resp.State.Get(context.Background(), &m).HasError())
	assert.False(t, m.Members.IsNull())
	assert.Empty(t, m.Members.Elements())
}

func TestTeamMembersRead_OverwriteModeTakesWhatTheServiceReports(t *testing.T) {
	t.Parallel()
	h := newTeamMembersHarness(t, []string{"a", "extra"})
	h.expectTeam()
	st := h.state(t, h.model("overwrite", "a", "b"))
	resp := &resource.ReadResponse{State: st}

	h.res.Read(context.Background(), resource.ReadRequest{State: st}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"a", "extra"}, teamMembersStateMembers(t, resp.State))
}

func TestTeamMembersRead_TeamGoneRemovesTheResource(t *testing.T) {
	t.Parallel()
	h := newTeamMembersHarness(t)
	h.core.EXPECT().GetTeam(gomock.Any(), gomock.Any()).Return(nil, teamMembersNotFound())
	st := h.state(t, h.model("add", "a"))
	resp := &resource.ReadResponse{State: st}

	h.res.Read(context.Background(), resource.ReadRequest{State: st}, resp)

	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the resource from state")
}

func TestTeamMembersRead_OtherErrorsAreReturned(t *testing.T) {
	t.Parallel()
	h := newTeamMembersHarness(t)
	h.core.EXPECT().GetTeam(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	st := h.state(t, h.model("add", "a"))
	resp := &resource.ReadResponse{State: st}

	h.res.Read(context.Background(), resource.ReadRequest{State: st}, resp)

	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

// core-086: deleting after the team or project was deleted outside Terraform
// succeeds, and touches no membership.
func TestTeamMembersDelete_TeamAlreadyGoneSucceeds(t *testing.T) {
	t.Parallel()
	h := newTeamMembersHarness(t)
	h.core.EXPECT().GetTeam(gomock.Any(), gomock.Any()).Return(nil, teamMembersNotFound())
	st := h.state(t, h.model("add", "a"))
	resp := &resource.DeleteResponse{State: st}

	h.res.Delete(context.Background(), resource.DeleteRequest{State: st}, resp)

	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, h.fake.removed)
}

func TestTeamMembersDelete_ProjectAlreadyGoneSucceeds(t *testing.T) {
	t.Parallel()
	h := newTeamMembersHarness(t)
	gone := azuredevops.WrappedError{
		StatusCode:       converter.Int(http.StatusBadRequest),
		TypeKey:          converter.String("ProjectDoesNotExistWithNameException"),
		Message:          converter.String("VS800075: The project with id 'x' does not exist, or you do not have permission to access it."),
		ExceptionId:      nil,
		CustomProperties: nil,
	}
	h.core.EXPECT().GetTeam(gomock.Any(), gomock.Any()).Return(nil, gone)
	st := h.state(t, h.model("add", "a"))
	resp := &resource.DeleteResponse{State: st}

	h.res.Delete(context.Background(), resource.DeleteRequest{State: st}, resp)

	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestTeamMembersDelete_OtherGetTeamErrorsFail(t *testing.T) {
	t.Parallel()
	h := newTeamMembersHarness(t)
	h.core.EXPECT().GetTeam(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	st := h.state(t, h.model("add", "a"))
	resp := &resource.DeleteResponse{State: st}

	h.res.Delete(context.Background(), resource.DeleteRequest{State: st}, resp)

	assert.True(t, resp.Diagnostics.HasError())
}

func TestTeamMembersDelete_AddModeRemovesTheManagedMembers(t *testing.T) {
	t.Parallel()
	h := newTeamMembersHarness(t, []string{"a", "b", "unmanaged"})
	h.expectTeam()
	st := h.state(t, h.model("add", "a", "b"))
	resp := &resource.DeleteResponse{State: st}

	h.res.Delete(context.Background(), resource.DeleteRequest{State: st}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.ElementsMatch(t, []string{teamMembersIdentityID("a").String(), teamMembersIdentityID("b").String()}, h.fake.removed)
}

// The service's membership reads lag a write: Create must wait for them and
// must store the written members, never what a stale read said.
func TestTeamMembersCreate_WaitsForAStaleReadAndStoresTheWrittenMembers(t *testing.T) {
	t.Parallel()
	// Reads: the pre-write read inside addTeamMembers is not used (add mode
	// resolves identities only); then stale twice, then the write is shown.
	h := newTeamMembersHarness(t, []string{}, []string{}, []string{"a"}, []string{"a", "b"})
	h.expectTeam()
	plan := h.plan(t, teamMembersModel{
		ID:        types.StringUnknown(),
		ProjectID: types.StringValue(h.team.ProjectId.String()),
		TeamID:    types.StringValue(h.team.Id.String()),
		Mode:      types.StringValue("add"),
		Members:   h.model("add", "a", "b").Members,
	})
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(context.Background()), nil)}}

	h.res.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"a", "b"}, teamMembersStateMembers(t, resp.State))
	assert.GreaterOrEqual(t, h.fake.reads, 4, "the create waited for the service to show the write")
	assert.ElementsMatch(t, []string{teamMembersIdentityID("a").String(), teamMembersIdentityID("b").String()}, h.fake.added)
}

func TestTeamMembersCreate_ServiceNeverShowingTheWriteIsAnError(t *testing.T) {
	t.Parallel()
	h := newTeamMembersHarness(t, []string{})
	h.expectTeam()
	h.res.converge = teamConvergeConfig{timeout: 20 * time.Millisecond, interval: time.Millisecond, stableReads: 1}
	plan := h.plan(t, teamMembersModel{
		ID:        types.StringUnknown(),
		ProjectID: types.StringValue(h.team.ProjectId.String()),
		TeamID:    types.StringValue(h.team.Id.String()),
		Mode:      types.StringValue("add"),
		Members:   h.model("add", "a").Members,
	})
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(context.Background()), nil)}}

	h.res.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "missing a")
}

func TestTeamMembersUpdate_AddModeWaitsForAStaleReadAndRemovesTheDropped(t *testing.T) {
	t.Parallel()
	h := newTeamMembersHarness(t, []string{"a"}, []string{"a"}, []string{"a", "c"})
	h.expectTeam()
	state := h.state(t, h.model("add", "a", "b"))
	plan := h.plan(t, h.model("add", "a", "c"))
	resp := &resource.UpdateResponse{State: state}

	h.res.Update(context.Background(), resource.UpdateRequest{State: state, Plan: plan}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"a", "c"}, teamMembersStateMembers(t, resp.State))
	assert.Equal(t, []string{teamMembersIdentityID("c").String()}, h.fake.added)
	assert.Equal(t, []string{teamMembersIdentityID("b").String()}, h.fake.removed)
}

func TestTeamMembersImportState_AdoptsEveryCurrentMemberInAddMode(t *testing.T) {
	t.Parallel()
	h := newTeamMembersHarness(t, []string{"b", "a"})
	h.expectTeam()
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(context.Background()), nil)}}

	h.res.ImportState(context.Background(), resource.ImportStateRequest{ID: h.team.ProjectId.String() + "/" + h.team.Id.String()}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var m teamMembersModel
	require.False(t, resp.State.Get(context.Background(), &m).HasError())
	assert.Equal(t, h.team.ProjectId.String()+"/"+h.team.Id.String(), m.ID.ValueString())
	assert.Equal(t, h.team.ProjectId.String(), m.ProjectID.ValueString())
	assert.Equal(t, h.team.Id.String(), m.TeamID.ValueString())
	assert.Equal(t, "add", m.Mode.ValueString())
	assert.Equal(t, []string{"a", "b"}, teamMembersStateMembers(t, resp.State))
}

func TestTeamMembersImportState_RejectsAMalformedID(t *testing.T) {
	t.Parallel()
	h := newTeamMembersHarness(t)
	for _, id := range []string{"", "only-one", "x/y", uuid.NewString() + "/" + uuid.NewString() + "/extra"} {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(context.Background()), nil)}}
		h.res.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		assert.Truef(t, resp.Diagnostics.HasError(), "id %q must be rejected", id)
	}
}

func TestTeamMembersImportState_MissingTeamIsAnError(t *testing.T) {
	t.Parallel()
	h := newTeamMembersHarness(t)
	h.core.EXPECT().GetTeam(gomock.Any(), gomock.Any()).Return(nil, teamMembersNotFound())
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(context.Background()), nil)}}

	h.res.ImportState(context.Background(), resource.ImportStateRequest{ID: uuid.NewString() + "/" + uuid.NewString()}, resp)

	assert.True(t, resp.Diagnostics.HasError())
}

func TestTeamMembersVisible(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"a"}, teamMembersVisible([]string{"a", "x"}, []string{"a", "b"}, false))
	assert.Equal(t, []string{"a", "x"}, teamMembersVisible([]string{"x", "a"}, []string{"a", "b"}, true))
	assert.Equal(t, []string{"a"}, teamMembersVisible([]string{"a", "a"}, []string{"a"}, false), "duplicates collapse")
	assert.NotNil(t, teamMembersVisible(nil, nil, false))
}

func TestSettleTeamMembersAfterWrite_WaitsForStableReads(t *testing.T) {
	t.Parallel()
	calls := 0
	reads := [][]string{{}, {"a"}, {"a", "b"}, {"a"}, {"a", "b"}, {"a", "b"}}
	read := func(context.Context) ([]string, error) {
		r := reads[min(calls, len(reads)-1)]
		calls++
		return r, nil
	}
	err := settleTeamMembersAfterWrite(context.Background(), read, []string{"a", "b"}, false, teamMembersFastConverge)
	require.NoError(t, err)
	assert.Equal(t, 6, calls, "a flip back to the stale view resets the count of stable reads")
}

func TestSettleTeamMembersAfterWrite_OverwriteWaitsForRemovalsToo(t *testing.T) {
	t.Parallel()
	calls := 0
	read := func(context.Context) ([]string, error) {
		calls++
		if calls < 3 {
			return []string{"a", "old"}, nil
		}
		return []string{"a"}, nil
	}
	require.NoError(t, settleTeamMembersAfterWrite(context.Background(), read, []string{"a"}, true, teamMembersFastConverge))
	assert.GreaterOrEqual(t, calls, 4)
}

func TestSettleTeamMembersAfterWrite_AddModeIgnoresUnmanagedMembers(t *testing.T) {
	t.Parallel()
	read := func(context.Context) ([]string, error) { return []string{"a", "unmanaged"}, nil }
	require.NoError(t, settleTeamMembersAfterWrite(context.Background(), read, []string{"a"}, false, teamMembersFastConverge))
}

func TestSettleTeamMembersAfterWrite_TimesOutWithAClearError(t *testing.T) {
	t.Parallel()
	read := func(context.Context) ([]string, error) { return nil, nil }
	cfg := teamConvergeConfig{timeout: 15 * time.Millisecond, interval: time.Millisecond, stableReads: 1}
	err := settleTeamMembersAfterWrite(context.Background(), read, []string{"a"}, false, cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "missing a")
	assert.Contains(t, err.Error(), "apply again")
}

func TestSettleTeamMembersAfterWrite_StopsWhenTheContextEnds(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	read := func(context.Context) ([]string, error) { return nil, nil }
	cfg := teamConvergeConfig{timeout: time.Hour, interval: time.Minute, stableReads: 1}
	err := settleTeamMembersAfterWrite(ctx, read, []string{"a"}, false, cfg)
	require.ErrorIs(t, err, context.Canceled)
}

func TestSettleTeamMembersAfterWrite_ReadErrorIsReturned(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	read := func(context.Context) ([]string, error) { return nil, boom }
	err := settleTeamMembersAfterWrite(context.Background(), read, []string{"a"}, false, teamMembersFastConverge)
	require.ErrorIs(t, err, boom)
}
