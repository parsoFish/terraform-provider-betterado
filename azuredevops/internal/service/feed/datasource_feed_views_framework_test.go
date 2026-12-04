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
	feedViewsListTestProjectID = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	feedViewsListTestLocalID   = uuid.MustParse("44444444-4444-4444-4444-444444444444")
	feedViewsListTestReleaseID = uuid.MustParse("55555555-5555-5555-5555-555555555555")
)

func feedViewsListTestSource(t *testing.T) (*feedViewsDataSource, *azdosdkmocks.MockFeedClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockFeedClient(gomock.NewController(t))
	return &feedViewsDataSource{client: &client.AggregatedClient{FeedClient: mock, Ctx: context.Background()}}, mock
}

func feedViewsListTestConfig(feed, project string) feedViewsDataSourceModel {
	cfg := feedViewsDataSourceModel{
		ID: types.StringNull(), FeedID: types.StringValue(feed), ProjectID: types.StringNull(),
		Views: types.ListNull(types.ObjectType{AttrTypes: feedViewsElemAttrTypes}),
	}
	if project != "" {
		cfg.ProjectID = types.StringValue(project)
	}
	return cfg
}

func TestFeedViewsDataSource_Read(t *testing.T) {
	d, mock := feedViewsListTestSource(t)
	implicit, release := feedapi.FeedViewTypeValues.Implicit, feedapi.FeedViewTypeValues.Release
	private, org := feedapi.FeedVisibilityValues.Private, feedapi.FeedVisibilityValues.Organization
	mock.EXPECT().GetFeedViews(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args feedapi.GetFeedViewsArgs) (*[]feedapi.FeedView, error) {
			assert.Equal(t, "my-feed", *args.FeedId)
			assert.Equal(t, feedViewsListTestProjectID.String(), *args.Project)
			return &[]feedapi.FeedView{
				{Id: &feedViewsListTestLocalID, Name: converter.String("Local"), Type: &implicit, Visibility: &private},
				{Id: &feedViewsListTestReleaseID, Name: converter.String("Release"), Type: &release, Visibility: &org},
			}, nil
		},
	)

	resp := feedListDSRead(t, d, feedViewsListTestConfig("my-feed", feedViewsListTestProjectID.String()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedViewsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "my-feed", got.ID.ValueString())

	elems := got.Views.Elements()
	require.Len(t, elems, 2)
	first := elems[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue(feedViewsListTestLocalID.String()), first["id"])
	assert.Equal(t, types.StringValue("Local"), first["name"])
	assert.Equal(t, types.StringValue("implicit"), first["type"])
	assert.Equal(t, types.StringValue("private"), first["visibility"])
	second := elems[1].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("release"), second["type"])
	assert.Equal(t, types.StringValue("organization"), second["visibility"])
}

func TestFeedViewsDataSource_Read_OrganisationFeed(t *testing.T) {
	d, mock := feedViewsListTestSource(t)
	mock.EXPECT().GetFeedViews(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args feedapi.GetFeedViewsArgs) (*[]feedapi.FeedView, error) {
			assert.Nil(t, args.Project)
			return &[]feedapi.FeedView{}, nil
		},
	)
	resp := feedListDSRead(t, d, feedViewsListTestConfig("my-feed", ""))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedViewsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Views.IsNull())
	assert.Empty(t, got.Views.Elements())
}

func TestFeedViewsDataSource_Read_Errors(t *testing.T) {
	for name, apiErr := range map[string]error{"failure": errors.New("boom"), "feed not found": feedListDSNotFound()} {
		t.Run(name, func(t *testing.T) {
			d, mock := feedViewsListTestSource(t)
			mock.EXPECT().GetFeedViews(gomock.Any(), gomock.Any()).Return(nil, apiErr)
			resp := feedListDSRead(t, d, feedViewsListTestConfig("my-feed", ""))
			require.True(t, resp.Diagnostics.HasError(), "a feed that is not there is an error, not an empty list")
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "my-feed")
		})
	}
}
