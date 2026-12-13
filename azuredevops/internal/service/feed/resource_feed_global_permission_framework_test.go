//go:build all || feed

package feed

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const feedGlobalPermissionTestDescriptor = "vssgp.Uy0xLTktMTU1MTM3NDI0NQ"

var (
	feedGlobalPermissionTestIdentityID  = uuid.MustParse("55555555-5555-5555-5555-555555555555")
	feedGlobalPermissionTestOtherID     = uuid.MustParse("66666666-6666-6666-6666-666666666666")
	feedGlobalPermissionTestStorageKey  = uuid.MustParse("77777777-7777-7777-7777-777777777777")
	feedGlobalPermissionTestLegacyDescr = "Microsoft.TeamFoundation.Identity;S-1-9-1"
)

type feedGlobalPermissionMocks struct {
	feed     *azdosdkmocks.MockFeedClient
	graph    *azdosdkmocks.MockGraphClient
	identity *azdosdkmocks.MockIdentityClient
}

func feedGlobalPermissionTestResource(t *testing.T) (*feedGlobalPermissionResource, feedGlobalPermissionMocks) {
	t.Helper()
	ctrl := gomock.NewController(t)
	m := feedGlobalPermissionMocks{
		feed:     azdosdkmocks.NewMockFeedClient(ctrl),
		graph:    azdosdkmocks.NewMockGraphClient(ctrl),
		identity: azdosdkmocks.NewMockIdentityClient(ctrl),
	}
	fast, fastTimeout := feedGlobalPermissionPollInterval, feedGlobalPermissionPollTimeout
	feedGlobalPermissionPollInterval, feedGlobalPermissionPollTimeout = time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { feedGlobalPermissionPollInterval, feedGlobalPermissionPollTimeout = fast, fastTimeout })
	return &feedGlobalPermissionResource{client: &client.AggregatedClient{
		FeedClient: m.feed, GraphClient: m.graph, IdentityClient: m.identity,
	}}, m
}

// expectIdentity stubs the descriptor to identity resolution.
func (m feedGlobalPermissionMocks) expectIdentity() {
	m.graph.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(&graph.GraphStorageKeyResult{Value: &feedGlobalPermissionTestStorageKey}, nil).AnyTimes()
	m.identity.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(&identity.Identity{
		Id: &feedGlobalPermissionTestIdentityID, Descriptor: &feedGlobalPermissionTestLegacyDescr,
	}, nil).AnyTimes()
}

func feedGlobalPermissionTestRows(role string) *[]feedapi.GlobalPermission {
	admin := feedapi.GlobalRoleValues.Administrator
	other := &feedapi.GlobalPermission{IdentityId: &feedGlobalPermissionTestOtherID, Role: &admin}
	rows := []feedapi.GlobalPermission{*other}
	if role != "" {
		r := feedapi.GlobalRole(role)
		rows = append(rows, feedapi.GlobalPermission{
			IdentityId: &feedGlobalPermissionTestIdentityID, IdentityDescriptor: &feedGlobalPermissionTestLegacyDescr, Role: &r,
		})
	}
	return &rows
}

func feedGlobalPermissionTestPlan(role string) feedGlobalPermissionModel {
	return feedGlobalPermissionModel{
		ID:                 types.StringUnknown(),
		IdentityDescriptor: types.StringValue(feedGlobalPermissionTestDescriptor),
		IdentityID:         types.StringUnknown(),
		Role:               types.StringValue(role),
	}
}

func feedGlobalPermissionTestState(role string) feedGlobalPermissionModel {
	return feedGlobalPermissionModel{
		ID:                 types.StringValue(feedGlobalPermissionTestDescriptor),
		IdentityDescriptor: types.StringValue(feedGlobalPermissionTestDescriptor),
		IdentityID:         types.StringValue(feedGlobalPermissionTestIdentityID.String()),
		Role:               types.StringValue(role),
	}
}

func TestFeedGlobalPermissionResource_Schema(t *testing.T) {
	s, _ := feedWP05Schema(t, NewFeedGlobalPermissionResource())
	assert.True(t, s.Schema.Attributes["identity_descriptor"].IsRequired())
	assert.True(t, s.Schema.Attributes["role"].IsRequired())
	assert.True(t, s.Schema.Attributes["identity_id"].IsComputed())
	assert.True(t, s.Schema.Attributes["id"].IsComputed())
}

func TestFeedGlobalPermissionResource_RoleValidator(t *testing.T) {
	for role, ok := range map[string]bool{"feedCreator": true, "administrator": true, "none": false, "custom": false, "Reader": false} {
		assert.Equal(t, ok, containsFeedString(feedGlobalPermissionRoles, role), role)
	}
}

// The write's reply shows the role: no read follows it, beyond the pre-create check.
func TestFeedGlobalPermissionResource_Create_StateFromWriteResponse(t *testing.T) {
	r, m := feedGlobalPermissionTestResource(t)
	m.expectIdentity()
	gomock.InOrder(
		m.feed.EXPECT().GetGlobalPermissions(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args feedapi.GetGlobalPermissionsArgs) (*[]feedapi.GlobalPermission, error) {
				assert.True(t, *args.IncludeIds, "identity ids are needed to match the row")
				return feedGlobalPermissionTestRows(""), nil
			},
		),
		m.feed.EXPECT().SetGlobalPermissions(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args feedapi.SetGlobalPermissionsArgs) (*[]feedapi.GlobalPermission, error) {
				require.Len(t, *args.GlobalPermissions, 1, "only this identity's row is sent")
				row := (*args.GlobalPermissions)[0]
				assert.Equal(t, feedGlobalPermissionTestLegacyDescr, *row.IdentityDescriptor)
				assert.Equal(t, feedapi.GlobalRoleValues.FeedCreator, *row.Role)
				return feedGlobalPermissionTestRows("feedCreator"), nil
			},
		),
	)

	resp := feedWP05Create(t, r, feedGlobalPermissionTestPlan("feedCreator"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedGlobalPermissionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, feedGlobalPermissionTestDescriptor, got.ID.ValueString())
	assert.Equal(t, feedGlobalPermissionTestIdentityID.String(), got.IdentityID.ValueString())
	assert.Equal(t, "feedCreator", got.Role.ValueString())
}

// A write whose reply does not show the role yet: the list is read until it does.
func TestFeedGlobalPermissionResource_Create_PollsStaleRead(t *testing.T) {
	r, m := feedGlobalPermissionTestResource(t)
	m.expectIdentity()
	gomock.InOrder(
		m.feed.EXPECT().GetGlobalPermissions(gomock.Any(), gomock.Any()).Return(feedGlobalPermissionTestRows(""), nil),
		m.feed.EXPECT().SetGlobalPermissions(gomock.Any(), gomock.Any()).Return(feedGlobalPermissionTestRows(""), nil),
		m.feed.EXPECT().GetGlobalPermissions(gomock.Any(), gomock.Any()).Return(feedGlobalPermissionTestRows(""), nil),
		m.feed.EXPECT().GetGlobalPermissions(gomock.Any(), gomock.Any()).Return(feedGlobalPermissionTestRows("feedCreator"), nil),
	)
	resp := feedWP05Create(t, r, feedGlobalPermissionTestPlan("feedCreator"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestFeedGlobalPermissionResource_Create_TimesOutClearly(t *testing.T) {
	r, m := feedGlobalPermissionTestResource(t)
	m.expectIdentity()
	m.feed.EXPECT().GetGlobalPermissions(gomock.Any(), gomock.Any()).Return(feedGlobalPermissionTestRows(""), nil).AnyTimes()
	m.feed.EXPECT().SetGlobalPermissions(gomock.Any(), gomock.Any()).Return(feedGlobalPermissionTestRows(""), nil)
	resp := feedWP05Create(t, r, feedGlobalPermissionTestPlan("feedCreator"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not serve role")
}

// A role the identity already holds is not adopted, so destroy cannot remove one Terraform did not grant.
func TestFeedGlobalPermissionResource_Create_RefusesExistingRole(t *testing.T) {
	r, m := feedGlobalPermissionTestResource(t)
	m.expectIdentity()
	m.feed.EXPECT().GetGlobalPermissions(gomock.Any(), gomock.Any()).Return(feedGlobalPermissionTestRows("administrator"), nil)
	resp := feedWP05Create(t, r, feedGlobalPermissionTestPlan("feedCreator"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "already holds")
}

func TestFeedGlobalPermissionResource_Create_Errors(t *testing.T) {
	r, m := feedGlobalPermissionTestResource(t)
	m.graph.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(nil, errors.New("no such descriptor"))
	resp := feedWP05Create(t, r, feedGlobalPermissionTestPlan("feedCreator"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no such descriptor")

	r, m = feedGlobalPermissionTestResource(t)
	m.expectIdentity()
	m.feed.EXPECT().GetGlobalPermissions(gomock.Any(), gomock.Any()).Return(feedGlobalPermissionTestRows(""), nil)
	m.feed.EXPECT().SetGlobalPermissions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp = feedWP05Create(t, r, feedGlobalPermissionTestPlan("feedCreator"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestFeedGlobalPermissionResource_Read(t *testing.T) {
	t.Run("refreshes the role", func(t *testing.T) {
		r, m := feedGlobalPermissionTestResource(t)
		m.expectIdentity()
		m.feed.EXPECT().GetGlobalPermissions(gomock.Any(), gomock.Any()).Return(feedGlobalPermissionTestRows("administrator"), nil)
		resp := feedWP05Read(t, r, feedGlobalPermissionTestState("feedCreator"))
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got feedGlobalPermissionModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "administrator", got.Role.ValueString())
	})
	t.Run("no row or role none removes the resource", func(t *testing.T) {
		for _, role := range []string{"", "none"} {
			r, m := feedGlobalPermissionTestResource(t)
			m.expectIdentity()
			m.feed.EXPECT().GetGlobalPermissions(gomock.Any(), gomock.Any()).Return(feedGlobalPermissionTestRows(role), nil)
			resp := feedWP05Read(t, r, feedGlobalPermissionTestState("feedCreator"))
			require.False(t, resp.Diagnostics.HasError())
			assert.True(t, resp.State.Raw.IsNull(), "role %q", role)
		}
	})
	t.Run("a list error is returned, not treated as gone", func(t *testing.T) {
		r, m := feedGlobalPermissionTestResource(t)
		m.expectIdentity()
		m.feed.EXPECT().GetGlobalPermissions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp := feedWP05Read(t, r, feedGlobalPermissionTestState("feedCreator"))
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
	t.Run("an import fills identity id and role", func(t *testing.T) {
		r, m := feedGlobalPermissionTestResource(t)
		m.expectIdentity()
		m.feed.EXPECT().GetGlobalPermissions(gomock.Any(), gomock.Any()).Return(feedGlobalPermissionTestRows("feedCreator"), nil)
		imported := feedWP05Import(t, r, feedGlobalPermissionTestDescriptor)
		require.False(t, imported.Diagnostics.HasError())
		var model feedGlobalPermissionModel
		require.False(t, imported.State.Get(context.Background(), &model).HasError())
		resp := feedWP05Read(t, r, model)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got feedGlobalPermissionModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "feedCreator", got.Role.ValueString())
		assert.Equal(t, feedGlobalPermissionTestIdentityID.String(), got.IdentityID.ValueString())
	})
}

// A group deleted outside Terraform: Read forgets the resource and Delete has nothing to undo.
func TestFeedGlobalPermissionResource_IdentityGone(t *testing.T) {
	r, m := feedGlobalPermissionTestResource(t)
	m.graph.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(nil, feedWP05NotFound())
	resp := feedWP05Read(t, r, feedGlobalPermissionTestState("feedCreator"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())

	r, m = feedGlobalPermissionTestResource(t)
	m.graph.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(nil, feedWP05NotFound())
	assert.False(t, feedWP05Delete(t, r, feedGlobalPermissionTestState("feedCreator")).Diagnostics.HasError())

	assert.False(t, utils.ResponseWasStatusCode(errors.New("boom"), http.StatusNotFound))
	assert.False(t, utils.ResponseWasStatusCode(nil, http.StatusNotFound))
}

func TestFeedGlobalPermissionResource_Update(t *testing.T) {
	r, m := feedGlobalPermissionTestResource(t)
	m.expectIdentity()
	m.feed.EXPECT().SetGlobalPermissions(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args feedapi.SetGlobalPermissionsArgs) (*[]feedapi.GlobalPermission, error) {
			assert.Equal(t, feedapi.GlobalRoleValues.Administrator, *(*args.GlobalPermissions)[0].Role)
			return feedGlobalPermissionTestRows("administrator"), nil
		},
	)
	plan := feedGlobalPermissionTestState("administrator")
	resp := feedWP05Update(t, r, plan, feedGlobalPermissionTestState("feedCreator"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedGlobalPermissionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "administrator", got.Role.ValueString())
}

// Delete sets the role to none for this identity only.
func TestFeedGlobalPermissionResource_Delete(t *testing.T) {
	r, m := feedGlobalPermissionTestResource(t)
	m.expectIdentity()
	m.feed.EXPECT().SetGlobalPermissions(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args feedapi.SetGlobalPermissionsArgs) (*[]feedapi.GlobalPermission, error) {
			require.Len(t, *args.GlobalPermissions, 1)
			assert.Equal(t, feedapi.GlobalRoleValues.None, *(*args.GlobalPermissions)[0].Role)
			assert.Equal(t, feedGlobalPermissionTestIdentityID, *(*args.GlobalPermissions)[0].IdentityId)
			return feedGlobalPermissionTestRows("none"), nil
		},
	)
	assert.False(t, feedWP05Delete(t, r, feedGlobalPermissionTestState("feedCreator")).Diagnostics.HasError())

	// The service omits the row once it holds no role: that is a successful removal.
	r, m = feedGlobalPermissionTestResource(t)
	m.expectIdentity()
	m.feed.EXPECT().SetGlobalPermissions(gomock.Any(), gomock.Any()).Return(feedGlobalPermissionTestRows(""), nil)
	assert.False(t, feedWP05Delete(t, r, feedGlobalPermissionTestState("feedCreator")).Diagnostics.HasError())

	r, m = feedGlobalPermissionTestResource(t)
	m.expectIdentity()
	m.feed.EXPECT().SetGlobalPermissions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	assert.True(t, feedWP05Delete(t, r, feedGlobalPermissionTestState("feedCreator")).Diagnostics.HasError())
}

func TestFeedGlobalPermissionResource_ImportState(t *testing.T) {
	r := &feedGlobalPermissionResource{}
	resp := feedWP05Import(t, r, "  "+feedGlobalPermissionTestDescriptor+" ")
	require.False(t, resp.Diagnostics.HasError())
	var got feedGlobalPermissionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, feedGlobalPermissionTestDescriptor, got.IdentityDescriptor.ValueString())
	assert.True(t, feedWP05Import(t, r, "").Diagnostics.HasError())
}

func TestFeedGlobalPermissionFind(t *testing.T) {
	assert.Nil(t, feedGlobalPermissionFind(nil, feedGlobalPermissionTestIdentityID))
	assert.Nil(t, feedGlobalPermissionFind(feedGlobalPermissionTestRows(""), feedGlobalPermissionTestIdentityID))
	got := feedGlobalPermissionFind(feedGlobalPermissionTestRows("feedCreator"), feedGlobalPermissionTestIdentityID)
	require.NotNil(t, got)
	assert.Equal(t, "feedCreator", feedGlobalPermissionRole(got))
	assert.Equal(t, "none", feedGlobalPermissionRole(nil))
	assert.Equal(t, "none", feedGlobalPermissionRole(&feedapi.GlobalPermission{Role: converter.ToPtr(feedapi.GlobalRoleValues.None)}))
}
