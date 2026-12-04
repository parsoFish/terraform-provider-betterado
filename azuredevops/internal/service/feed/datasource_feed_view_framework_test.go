//go:build all || feed

package feed

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func feedViewDataSourceTest(t *testing.T) (*feedViewDataSource, *azdosdkmocks.MockFeedClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockFeedClient(gomock.NewController(t))
	return &feedViewDataSource{client: &client.AggregatedClient{FeedClient: mock, Ctx: context.Background()}}, mock
}

func feedViewDataSourceConfig(viewID, name string) feedViewDataSourceModel {
	cfg := feedViewDataSourceModel{
		ID:         types.StringNull(),
		FeedID:     types.StringValue(feedViewTestFeedID.String()),
		ProjectID:  types.StringNull(),
		ViewID:     types.StringNull(),
		Name:       types.StringNull(),
		Visibility: types.StringNull(),
		Type:       types.StringNull(),
	}
	if viewID != "" {
		cfg.ViewID = types.StringValue(viewID)
	}
	if name != "" {
		cfg.Name = types.StringValue(name)
	}
	return cfg
}

func TestFeedViewDataSource_Read_ByName(t *testing.T) {
	d, mock := feedViewDataSourceTest(t)
	mock.EXPECT().GetFeedView(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args feedapi.GetFeedViewArgs) (*feedapi.FeedView, error) {
			assert.Equal(t, "Release", *args.ViewId, "a name is sent in place of the id")
			assert.Nil(t, args.Project)
			return feedViewTestAPI("Release", feedapi.FeedVisibilityValues.Collection), nil
		},
	)

	resp := feedWP05ReadDataSource(t, d, feedViewDataSourceConfig("", "Release"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedViewDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, feedViewTestViewID.String(), got.ID.ValueString())
	assert.Equal(t, feedViewTestViewID.String(), got.ViewID.ValueString())
	assert.Equal(t, "Release", got.Name.ValueString())
	assert.Equal(t, "collection", got.Visibility.ValueString())
	assert.Equal(t, "release", got.Type.ValueString())
}

func TestFeedViewDataSource_Read_ByID(t *testing.T) {
	d, mock := feedViewDataSourceTest(t)
	mock.EXPECT().GetFeedView(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args feedapi.GetFeedViewArgs) (*feedapi.FeedView, error) {
			assert.Equal(t, feedViewTestViewID.String(), *args.ViewId)
			return feedViewTestAPI("Prerelease", feedapi.FeedVisibilityValues.Private), nil
		},
	)
	resp := feedWP05ReadDataSource(t, d, feedViewDataSourceConfig(feedViewTestViewID.String(), ""))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedViewDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Prerelease", got.Name.ValueString())
}

func TestFeedViewDataSource_Read_Errors(t *testing.T) {
	d, mock := feedViewDataSourceTest(t)
	mock.EXPECT().GetFeedView(gomock.Any(), gomock.Any()).Return(nil, feedWP05NotFound())
	resp := feedWP05ReadDataSource(t, d, feedViewDataSourceConfig("", "Missing"))
	require.True(t, resp.Diagnostics.HasError(), "a missing view is an error, not an empty result")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")

	d, mock = feedViewDataSourceTest(t)
	mock.EXPECT().GetFeedView(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp = feedWP05ReadDataSource(t, d, feedViewDataSourceConfig("", "Release"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
