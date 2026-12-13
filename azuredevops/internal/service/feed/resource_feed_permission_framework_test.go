//go:build all || feed

package feed

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	feedPermissionTestFeedID    = "11111111-1111-1111-1111-111111111111"
	feedPermissionTestProjectID = "22222222-2222-2222-2222-222222222222"
	feedPermissionTestSubject   = "vssgp.Uy0xLTktMTIzNA"
	feedPermissionTestIdentity  = "Microsoft.TeamFoundation.Identity;S-1-9-1234"
)

type feedPermissionTestHarness struct {
	ctx      context.Context
	res      *feedPermissionFrameworkResource
	feed     *azdosdkmocks.MockFeedClient
	graph    *azdosdkmocks.MockGraphClient
	identity *azdosdkmocks.MockIdentityClient
	storage  uuid.UUID
	identID  uuid.UUID
}

// feedPermissionNewTestHarness wires the resource to gomock clients that
// resolve feedPermissionTestSubject to feedPermissionTestIdentity.
func feedPermissionNewTestHarness(t *testing.T) *feedPermissionTestHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	h := &feedPermissionTestHarness{
		ctx:      context.Background(),
		feed:     azdosdkmocks.NewMockFeedClient(ctrl),
		graph:    azdosdkmocks.NewMockGraphClient(ctrl),
		identity: azdosdkmocks.NewMockIdentityClient(ctrl),
		storage:  uuid.MustParse("33333333-3333-3333-3333-333333333333"),
		identID:  uuid.MustParse("44444444-4444-4444-4444-444444444444"),
	}
	h.res = &feedPermissionFrameworkResource{
		client: &client.AggregatedClient{
			FeedClient:     h.feed,
			GraphClient:    h.graph,
			IdentityClient: h.identity,
		},
		pollInterval: time.Millisecond,
		pollTimeout:  200 * time.Millisecond,
	}
	h.graph.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).
		Return(&graph.GraphStorageKeyResult{Value: &h.storage}, nil).AnyTimes()
	h.identity.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).
		Return(&identity.Identity{Id: &h.identID, Descriptor: converter.String(feedPermissionTestIdentity)}, nil).AnyTimes()
	return h
}

func feedPermissionTestSchema(t *testing.T, r *feedPermissionFrameworkResource) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema must build: %v", resp.Diagnostics)
	return resp
}

func feedPermissionTestModel(projectID, role string) feedPermissionModel {
	m := feedPermissionModel{
		ID:                 types.StringUnknown(),
		FeedID:             types.StringValue(feedPermissionTestFeedID),
		IdentityDescriptor: types.StringValue(feedPermissionTestSubject),
		IdentityID:         types.StringUnknown(),
		Role:               types.StringValue(role),
		ProjectID:          types.StringNull(),
		DisplayName:        types.StringUnknown(),
		IsInheritedRole:    types.BoolUnknown(),
	}
	if projectID != "" {
		m.ProjectID = types.StringValue(projectID)
	}
	return m
}

func feedPermissionTestPlan(t *testing.T, h *feedPermissionTestHarness, m feedPermissionModel) tfsdk.Plan {
	t.Helper()
	sch := feedPermissionTestSchema(t, h.res).Schema
	plan := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(h.ctx), nil)}
	require.False(t, plan.Set(h.ctx, &m).HasError())
	return plan
}

func feedPermissionTestState(t *testing.T, h *feedPermissionTestHarness, m feedPermissionModel) tfsdk.State {
	t.Helper()
	sch := feedPermissionTestSchema(t, h.res).Schema
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(h.ctx), nil)}
	require.False(t, state.Set(h.ctx, &m).HasError())
	return state
}

func feedPermissionRow(role feedapi.FeedRole, inherited bool) feedapi.FeedPermission {
	return feedapi.FeedPermission{
		IdentityDescriptor: converter.String(feedPermissionTestIdentity),
		Role:               &role,
		IsInheritedRole:    converter.Bool(inherited),
	}
}

func feedPermissionNotFoundErr() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound), Message: converter.String("not found")}
}

func feedPermissionServerErr() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(http.StatusInternalServerError), Message: converter.String("boom")}
}

func TestUnitFeedPermission_schemaExposesIsInheritedRole(t *testing.T) {
	r := &feedPermissionFrameworkResource{}
	attr, ok := feedPermissionTestSchema(t, r).Schema.Attributes["is_inherited_role"]
	require.True(t, ok, "is_inherited_role must be in the schema")
	assert.True(t, attr.IsComputed())
	assert.False(t, attr.IsRequired())
	assert.False(t, attr.IsOptional())
}

func TestUnitFeedPermission_resourceIDMatchesImportForms(t *testing.T) {
	assert.Equal(t, feedPermissionTestFeedID+"/"+feedPermissionTestSubject,
		feedPermissionResourceID("", feedPermissionTestFeedID, feedPermissionTestSubject))
	assert.Equal(t, feedPermissionTestProjectID+"/"+feedPermissionTestFeedID+"/"+feedPermissionTestSubject,
		feedPermissionResourceID(feedPermissionTestProjectID, feedPermissionTestFeedID, feedPermissionTestSubject))
}

// The service listing is filtered by identity descriptor, and the inherited
// flag is never sent: live, ExcludeInheritedPermissions relabels inherited rows
// as direct instead of dropping them.
func TestUnitFeedPermission_findPermissionFiltersByIdentityAndKeepsInheritedRows(t *testing.T) {
	h := feedPermissionNewTestHarness(t)
	h.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args feedapi.GetFeedPermissionsArgs) (*[]feedapi.FeedPermission, error) {
			require.NotNil(t, args.IdentityDescriptor)
			assert.Equal(t, feedPermissionTestIdentity, *args.IdentityDescriptor)
			assert.Nil(t, args.ExcludeInheritedPermissions)
			assert.Equal(t, feedPermissionTestFeedID, *args.FeedId)
			assert.Nil(t, args.Project)
			return &[]feedapi.FeedPermission{}, nil
		})

	_, err := h.res.findPermission(context.Background(), feedPermissionTestFeedID, "", feedPermissionTestIdentity)
	require.Error(t, err)
}

func TestUnitFeedPermission_findPermissionPrefersTheDirectRow(t *testing.T) {
	h := feedPermissionNewTestHarness(t)
	rows := []feedapi.FeedPermission{
		feedPermissionRow(feedapi.FeedRoleValues.Administrator, true),
		feedPermissionRow(feedapi.FeedRoleValues.Reader, false),
	}
	h.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(&rows, nil)

	perm, err := h.res.findPermission(context.Background(), feedPermissionTestFeedID, "", feedPermissionTestIdentity)
	require.NoError(t, err)
	assert.Equal(t, feedapi.FeedRoleValues.Reader, *perm.Role, "the inherited administrator row must not be read back as the managed role")
}

func TestUnitFeedPermission_findPermissionIgnoresInheritedAndNoneRows(t *testing.T) {
	for name, rows := range map[string][]feedapi.FeedPermission{
		"inherited only":        {feedPermissionRow(feedapi.FeedRoleValues.Administrator, true)},
		"none left by a delete": {feedPermissionRow(feedapi.FeedRoleValues.None, false)},
		"other identity": {{
			IdentityDescriptor: converter.String("Microsoft.TeamFoundation.Identity;S-1-9-other"),
			Role:               &feedapi.FeedRoleValues.Reader,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			h := feedPermissionNewTestHarness(t)
			h.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(&rows, nil)
			perm, err := h.res.findPermission(context.Background(), feedPermissionTestFeedID, "", feedPermissionTestIdentity)
			assert.Nil(t, perm)
			require.Error(t, err)
			assert.True(t, isFeedPermissionNotFound(err))
		})
	}
}

func isFeedPermissionNotFound(err error) bool {
	wrapped, ok := err.(azuredevops.WrappedError)
	return ok && wrapped.StatusCode != nil && *wrapped.StatusCode == http.StatusNotFound
}

func TestUnitFeedPermission_readSetsDerivedIDAndInheritedFlag(t *testing.T) {
	h := feedPermissionNewTestHarness(t)
	rows := []feedapi.FeedPermission{feedPermissionRow(feedapi.FeedRoleValues.Contributor, false)}
	h.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(&rows, nil)

	prior := feedPermissionTestModel(feedPermissionTestProjectID, "reader")
	prior.ID = types.StringValue("fp-legacy-random-id")
	prior.DisplayName = types.StringNull()
	resp := resource.ReadResponse{State: feedPermissionTestState(t, h, prior)}
	h.res.Read(h.ctx, resource.ReadRequest{State: resp.State}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got feedPermissionModel
	require.False(t, resp.State.Get(h.ctx, &got).HasError())
	assert.Equal(t, feedPermissionResourceID(feedPermissionTestProjectID, feedPermissionTestFeedID, feedPermissionTestSubject), got.ID.ValueString(),
		"a legacy random id is replaced by the derived one on refresh")
	assert.Equal(t, "contributor", got.Role.ValueString())
	assert.False(t, got.IsInheritedRole.IsNull())
	assert.False(t, got.IsInheritedRole.ValueBool())
	assert.Equal(t, h.identID.String(), got.IdentityID.ValueString())
	assert.False(t, got.DisplayName.IsNull(), "display_name is always known after a read")
}

func TestUnitFeedPermission_readDropsAResourceWhoseDirectRoleIsGone(t *testing.T) {
	h := feedPermissionNewTestHarness(t)
	// Only the inherited row remains: the directly set role was removed outside
	// Terraform and the inherited one must not mask that.
	rows := []feedapi.FeedPermission{feedPermissionRow(feedapi.FeedRoleValues.Reader, true)}
	h.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(&rows, nil)

	prior := feedPermissionTestModel("", "reader")
	prior.ID = types.StringValue("x")
	prior.DisplayName = types.StringValue("")
	resp := resource.ReadResponse{State: feedPermissionTestState(t, h, prior)}
	h.res.Read(h.ctx, resource.ReadRequest{State: resp.State}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "state must be removed")
}

func TestUnitFeedPermission_readReturnsNon404ErrorsAndKeepsState(t *testing.T) {
	h := feedPermissionNewTestHarness(t)
	h.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(nil, feedPermissionServerErr())

	prior := feedPermissionTestModel("", "reader")
	prior.ID = types.StringValue("x")
	prior.DisplayName = types.StringValue("")
	resp := resource.ReadResponse{State: feedPermissionTestState(t, h, prior)}
	h.res.Read(h.ctx, resource.ReadRequest{State: resp.State}, &resp)

	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a server error is not 'gone'")
}

// A write followed by a read that still shows the old state must not become
// the resource state: Create waits for the row to carry the written role, and
// an inherited row for the same identity is not a conflict.
func TestUnitFeedPermission_createWaitsOutAStaleReadAndIgnoresInheritedRows(t *testing.T) {
	h := feedPermissionNewTestHarness(t)
	inheritedOnly := []feedapi.FeedPermission{feedPermissionRow(feedapi.FeedRoleValues.Administrator, true)}
	stale := []feedapi.FeedPermission{feedPermissionRow(feedapi.FeedRoleValues.None, false)}
	fresh := []feedapi.FeedPermission{
		feedPermissionRow(feedapi.FeedRoleValues.Administrator, true),
		feedPermissionRow(feedapi.FeedRoleValues.Reader, false),
	}
	gomock.InOrder(
		h.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(&inheritedOnly, nil), // conflict check
		h.feed.EXPECT().SetFeedPermissions(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, args feedapi.SetFeedPermissionsArgs) (*[]feedapi.FeedPermission, error) {
				require.Len(t, *args.FeedPermission, 1)
				assert.Equal(t, feedapi.FeedRoleValues.Reader, *(*args.FeedPermission)[0].Role)
				return nil, nil
			}),
		h.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(&stale, nil),
		h.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(&fresh, nil),
		// another replica still lags: the streak starts again
		h.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(&stale, nil),
		h.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(&fresh, nil).Times(feedSettleStableReads),
	)

	plan := feedPermissionTestPlan(t, h, feedPermissionTestModel("", "reader"))
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema, Raw: tftypes.NewValue(plan.Schema.Type().TerraformType(h.ctx), nil)}}
	h.res.Create(h.ctx, resource.CreateRequest{Plan: plan}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got feedPermissionModel
	require.False(t, resp.State.Get(h.ctx, &got).HasError())
	assert.Equal(t, "reader", got.Role.ValueString())
	assert.Equal(t, feedPermissionTestFeedID+"/"+feedPermissionTestSubject, got.ID.ValueString())
	assert.False(t, got.IsInheritedRole.IsUnknown())
	assert.False(t, got.IsInheritedRole.ValueBool())
	assert.False(t, got.DisplayName.IsUnknown(), "display_name must be known after apply")
}

func TestUnitFeedPermission_createRefusesAnExistingDirectPermission(t *testing.T) {
	h := feedPermissionNewTestHarness(t)
	rows := []feedapi.FeedPermission{feedPermissionRow(feedapi.FeedRoleValues.Reader, false)}
	h.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(&rows, nil)

	plan := feedPermissionTestPlan(t, h, feedPermissionTestModel("", "reader"))
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema, Raw: tftypes.NewValue(plan.Schema.Type().TerraformType(h.ctx), nil)}}
	h.res.Create(h.ctx, resource.CreateRequest{Plan: plan}, &resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Conflict")
}

func TestUnitFeedPermission_updateWaitsForTheNewRoleNotTheOldRow(t *testing.T) {
	h := feedPermissionNewTestHarness(t)
	old := []feedapi.FeedPermission{feedPermissionRow(feedapi.FeedRoleValues.Reader, false)}
	updated := []feedapi.FeedPermission{feedPermissionRow(feedapi.FeedRoleValues.Contributor, false)}
	gomock.InOrder(
		h.feed.EXPECT().SetFeedPermissions(gomock.Any(), gomock.Any()).Return(nil, nil),
		// The row exists but still carries the old role: the poll must go on.
		h.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(&old, nil),
		h.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(&updated, nil).Times(feedSettleStableReads),
	)

	prior := feedPermissionTestModel("", "reader")
	prior.ID = types.StringValue(feedPermissionTestFeedID + "/" + feedPermissionTestSubject)
	prior.IdentityID = types.StringValue(h.identID.String())
	prior.DisplayName = types.StringValue("")
	prior.IsInheritedRole = types.BoolValue(false)
	planModel := prior
	planModel.Role = types.StringValue("contributor")

	req := resource.UpdateRequest{
		Plan:  feedPermissionTestPlan(t, h, planModel),
		State: feedPermissionTestState(t, h, prior),
	}
	resp := resource.UpdateResponse{State: req.State}
	h.res.Update(h.ctx, req, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got feedPermissionModel
	require.False(t, resp.State.Get(h.ctx, &got).HasError())
	assert.Equal(t, "contributor", got.Role.ValueString())
	assert.Equal(t, prior.ID.ValueString(), got.ID.ValueString())
	assert.False(t, got.IsInheritedRole.IsUnknown())
}

func TestUnitFeedPermission_waitForPermissionTimesOutWithAClearError(t *testing.T) {
	h := feedPermissionNewTestHarness(t)
	rows := []feedapi.FeedPermission{feedPermissionRow(feedapi.FeedRoleValues.Reader, false)}
	h.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(&rows, nil).MinTimes(1)

	_, err := h.res.waitForPermission(h.ctx, feedPermissionTestFeedID, "", feedPermissionTestIdentity, feedapi.FeedRoleValues.Administrator)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "timed out")
	assert.Contains(t, err.Error(), "administrator")
	assert.Contains(t, err.Error(), "direct reader")
}

func TestUnitFeedPermission_waitForPermissionHonoursContextAndNon404Errors(t *testing.T) {
	h := feedPermissionNewTestHarness(t)
	h.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(nil, feedPermissionServerErr())
	_, err := h.res.waitForPermission(h.ctx, feedPermissionTestFeedID, "", feedPermissionTestIdentity, feedapi.FeedRoleValues.Reader)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "boom")

	h2 := feedPermissionNewTestHarness(t)
	h2.res.pollTimeout = time.Minute
	h2.feed.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(nil, feedPermissionNotFoundErr()).AnyTimes()
	ctx, cancel := context.WithCancel(h2.ctx)
	cancel()
	_, err = h2.res.waitForPermission(ctx, feedPermissionTestFeedID, "", feedPermissionTestIdentity, feedapi.FeedRoleValues.Reader)
	require.Error(t, err)
	assert.ErrorIs(t, err, context.Canceled)
}

func TestUnitFeedPermission_importSetsTheIDInBothForms(t *testing.T) {
	cases := map[string]struct{ project, feed, descriptor string }{
		feedPermissionTestFeedID + "/" + feedPermissionTestSubject:                                     {"", feedPermissionTestFeedID, feedPermissionTestSubject},
		feedPermissionTestProjectID + "/" + feedPermissionTestFeedID + "/" + feedPermissionTestSubject: {feedPermissionTestProjectID, feedPermissionTestFeedID, feedPermissionTestSubject},
	}
	for id, want := range cases {
		t.Run(id, func(t *testing.T) {
			h := feedPermissionNewTestHarness(t)
			sch := feedPermissionTestSchema(t, h.res).Schema
			resp := resource.ImportStateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(h.ctx), nil)}}
			h.res.ImportState(h.ctx, resource.ImportStateRequest{ID: id}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			var got feedPermissionModel
			require.False(t, resp.State.Get(h.ctx, &got).HasError())
			assert.Equal(t, id, got.ID.ValueString())
			assert.Equal(t, want.feed, got.FeedID.ValueString())
			assert.Equal(t, want.descriptor, got.IdentityDescriptor.ValueString())
			assert.Equal(t, want.project, got.ProjectID.ValueString())
		})
	}
}

func TestUnitFeedPermission_importRejectsMalformedIDs(t *testing.T) {
	for _, id := range []string{"", "only-one", "/" + feedPermissionTestSubject, feedPermissionTestFeedID + "/", "a//b"} {
		t.Run(id, func(t *testing.T) {
			h := feedPermissionNewTestHarness(t)
			sch := feedPermissionTestSchema(t, h.res).Schema
			resp := resource.ImportStateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(h.ctx), nil)}}
			h.res.ImportState(h.ctx, resource.ImportStateRequest{ID: id}, &resp)
			assert.True(t, resp.Diagnostics.HasError(), "import id %q must be rejected", id)
		})
	}
}
