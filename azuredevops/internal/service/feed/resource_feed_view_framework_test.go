//go:build all || feed

package feed

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	feedViewTestFeedID    = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	feedViewTestProjectID = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	feedViewTestViewID    = uuid.MustParse("33333333-3333-3333-3333-333333333333")
)

func feedViewTestResource(t *testing.T) (*feedViewResource, *azdosdkmocks.MockFeedClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockFeedClient(gomock.NewController(t))
	return &feedViewResource{client: &client.AggregatedClient{FeedClient: mock, Ctx: context.Background()}}, mock
}

func feedViewTestModel() feedViewModel {
	return feedViewModel{
		ID:         types.StringUnknown(),
		FeedID:     types.StringValue(feedViewTestFeedID.String()),
		ProjectID:  types.StringValue(feedViewTestProjectID.String()),
		Name:       types.StringValue("Prerelease"),
		Visibility: types.StringValue("collection"),
		Type:       types.StringUnknown(),
	}
}

func feedViewTestAPI(name string, vis feedapi.FeedVisibility) *feedapi.FeedView {
	typ := feedapi.FeedViewTypeValues.Release
	return &feedapi.FeedView{Id: &feedViewTestViewID, Name: converter.String(name), Visibility: &vis, Type: &typ}
}

func TestFeedViewResource_Schema(t *testing.T) {
	s, _ := feedWP05Schema(t, NewFeedViewResource())
	for _, name := range []string{"feed_id", "name"} {
		assert.True(t, s.Schema.Attributes[name].IsRequired(), name)
	}
	assert.True(t, s.Schema.Attributes["project_id"].IsOptional())
	assert.True(t, s.Schema.Attributes["visibility"].IsOptional())
	assert.True(t, s.Schema.Attributes["visibility"].IsComputed())
	assert.True(t, s.Schema.Attributes["type"].IsComputed())
	assert.False(t, s.Schema.Attributes["type"].IsOptional())
}

// The create reply is the object; state is built from it, no read follows.
func TestFeedViewResource_Create_StateFromWriteResponse(t *testing.T) {
	r, mock := feedViewTestResource(t)
	mock.EXPECT().CreateFeedView(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args feedapi.CreateFeedViewArgs) (*feedapi.FeedView, error) {
			assert.Equal(t, feedViewTestFeedID.String(), *args.FeedId)
			assert.Equal(t, feedViewTestProjectID.String(), *args.Project)
			assert.Equal(t, "Prerelease", *args.View.Name)
			assert.Equal(t, feedapi.FeedVisibilityValues.Collection, *args.View.Visibility)
			assert.Equal(t, feedapi.FeedViewTypeValues.Release, *args.View.Type, "the service accepts only release")
			return feedViewTestAPI("Prerelease", feedapi.FeedVisibilityValues.Collection), nil
		},
	)

	resp := feedWP05Create(t, r, feedViewTestModel())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got feedViewModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, feedViewTestViewID.String(), got.ID.ValueString())
	assert.Equal(t, "release", got.Type.ValueString())
	assert.Equal(t, "collection", got.Visibility.ValueString())
}

// An omitted visibility is sent as absent and filled from the reply.
func TestFeedViewResource_Create_VisibilityComputed(t *testing.T) {
	r, mock := feedViewTestResource(t)
	plan := feedViewTestModel()
	plan.Visibility = types.StringUnknown()
	mock.EXPECT().CreateFeedView(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args feedapi.CreateFeedViewArgs) (*feedapi.FeedView, error) {
			assert.Nil(t, args.View.Visibility)
			return feedViewTestAPI("Prerelease", feedapi.FeedVisibilityValues.Organization), nil
		},
	)
	resp := feedWP05Create(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedViewModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "organization", got.Visibility.ValueString())
}

func TestFeedViewResource_Create_Errors(t *testing.T) {
	r, mock := feedViewTestResource(t)
	mock.EXPECT().CreateFeedView(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := feedWP05Create(t, r, feedViewTestModel())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")

	r, mock = feedViewTestResource(t)
	mock.EXPECT().CreateFeedView(gomock.Any(), gomock.Any()).Return(&feedapi.FeedView{}, nil)
	resp = feedWP05Create(t, r, feedViewTestModel())
	require.True(t, resp.Diagnostics.HasError(), "a reply without an id is an error")
}

// A rename whose follow-up read would still show the old name: the update reply
// is trusted, and no read is issued.
func TestFeedViewResource_Update_StateFromWriteResponse(t *testing.T) {
	r, mock := feedViewTestResource(t)
	state := feedViewTestModel()
	state.ID = types.StringValue(feedViewTestViewID.String())
	state.Type = types.StringValue("release")
	plan := state
	plan.Name = types.StringValue("Release")
	plan.Visibility = types.StringValue("private")

	mock.EXPECT().UpdateFeedView(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args feedapi.UpdateFeedViewArgs) (*feedapi.FeedView, error) {
			assert.Equal(t, feedViewTestViewID.String(), *args.ViewId)
			assert.Equal(t, "Release", *args.View.Name)
			return feedViewTestAPI("Release", feedapi.FeedVisibilityValues.Private), nil
		},
	)

	resp := feedWP05Update(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedViewModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Release", got.Name.ValueString())
	assert.Equal(t, "private", got.Visibility.ValueString())
	assert.Equal(t, feedViewTestViewID.String(), got.ID.ValueString())
}

func TestFeedViewResource_Read(t *testing.T) {
	state := feedViewTestModel()
	state.ID = types.StringValue(feedViewTestViewID.String())
	state.Type = types.StringValue("release")

	t.Run("refreshes drift", func(t *testing.T) {
		r, mock := feedViewTestResource(t)
		mock.EXPECT().GetFeedView(gomock.Any(), gomock.Any()).Return(feedViewTestAPI("Renamed", feedapi.FeedVisibilityValues.Private), nil)
		resp := feedWP05Read(t, r, state)
		require.False(t, resp.Diagnostics.HasError())
		var got feedViewModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "Renamed", got.Name.ValueString())
	})
	t.Run("404 removes the resource", func(t *testing.T) {
		r, mock := feedViewTestResource(t)
		mock.EXPECT().GetFeedView(gomock.Any(), gomock.Any()).Return(nil, feedWP05NotFound())
		resp := feedWP05Read(t, r, state)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull(), "the resource is gone from state")
	})
	t.Run("another error is returned and state kept", func(t *testing.T) {
		r, mock := feedViewTestResource(t)
		mock.EXPECT().GetFeedView(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp := feedWP05Read(t, r, state)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestFeedViewResource_Delete(t *testing.T) {
	state := feedViewTestModel()
	state.ID = types.StringValue(feedViewTestViewID.String())
	state.Type = types.StringValue("release")

	r, mock := feedViewTestResource(t)
	mock.EXPECT().DeleteFeedView(gomock.Any(), gomock.Any()).Return(nil)
	assert.False(t, feedWP05Delete(t, r, state).Diagnostics.HasError())

	r, mock = feedViewTestResource(t)
	mock.EXPECT().DeleteFeedView(gomock.Any(), gomock.Any()).Return(feedWP05NotFound())
	assert.False(t, feedWP05Delete(t, r, state).Diagnostics.HasError(), "an already deleted view is not an error")

	r, mock = feedViewTestResource(t)
	mock.EXPECT().DeleteFeedView(gomock.Any(), gomock.Any()).Return(errors.New("boom"))
	assert.True(t, feedWP05Delete(t, r, state).Diagnostics.HasError())
}

func TestFeedViewResource_ImportState(t *testing.T) {
	r := &feedViewResource{}
	resp := feedWP05Import(t, r, feedViewTestFeedID.String()+"/"+feedViewTestViewID.String())
	require.False(t, resp.Diagnostics.HasError())
	var got feedViewModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, feedViewTestViewID.String(), got.ID.ValueString())
	assert.True(t, got.ProjectID.IsNull())

	resp = feedWP05Import(t, r, feedViewTestProjectID.String()+"/"+feedViewTestFeedID.String()+"/"+feedViewTestViewID.String())
	require.False(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, feedViewTestProjectID.String(), got.ProjectID.ValueString())
	assert.Equal(t, feedViewTestFeedID.String(), got.FeedID.ValueString())

	for _, bad := range []string{"", "one", "a/b/c/d", "a//c"} {
		assert.True(t, feedWP05Import(t, r, bad).Diagnostics.HasError(), "id %q", bad)
	}
}
