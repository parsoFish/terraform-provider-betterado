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
	feedsListTestProjectID = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	feedsListTestFeedID    = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	feedsListTestViewID    = uuid.MustParse("33333333-3333-3333-3333-333333333333")
)

func feedsListTestSource(t *testing.T) (*feedsDataSource, *azdosdkmocks.MockFeedClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockFeedClient(gomock.NewController(t))
	return &feedsDataSource{client: &client.AggregatedClient{FeedClient: mock, Ctx: context.Background()}}, mock
}

func feedsListTestConfig(project, role string) feedsDataSourceModel {
	cfg := feedsDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), FeedRole: types.StringNull(),
		Feeds: types.ListNull(types.ObjectType{AttrTypes: feedsListElemAttrTypes}),
	}
	if project != "" {
		cfg.ProjectID = types.StringValue(project)
	}
	if role != "" {
		cfg.FeedRole = types.StringValue(role)
	}
	return cfg
}

func TestFeedsDataSource_Read(t *testing.T) {
	d, mock := feedsListTestSource(t)
	capabilities := feedapi.FeedCapabilities("defaultCapabilities")
	mock.EXPECT().GetFeeds(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args feedapi.GetFeedsArgs) (*[]feedapi.Feed, error) {
			assert.Equal(t, feedsListTestProjectID.String(), *args.Project)
			require.NotNil(t, args.FeedRole)
			assert.Equal(t, feedapi.FeedRoleValues.Administrator, *args.FeedRole)
			return &[]feedapi.Feed{
				{
					Id: &feedsListTestFeedID, Name: converter.String("one"), Description: converter.String("first"),
					FullyQualifiedName: converter.String("one"), DefaultViewId: &feedsListTestViewID,
					Project:      &feedapi.ProjectReference{Id: &feedsListTestProjectID},
					Capabilities: &capabilities, UpstreamEnabled: converter.Bool(true),
				},
				{Name: converter.String("bare")},
			}, nil
		},
	)

	resp := feedListDSRead(t, d, feedsListTestConfig(feedsListTestProjectID.String(), "administrator"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, feedsListTestProjectID.String(), got.ID.ValueString())

	elems := got.Feeds.Elements()
	require.Len(t, elems, 2)
	first := elems[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue(feedsListTestFeedID.String()), first["id"])
	assert.Equal(t, types.StringValue("one"), first["name"])
	assert.Equal(t, types.StringValue("first"), first["description"])
	assert.Equal(t, types.StringValue(feedsListTestProjectID.String()), first["project_id"])
	assert.Equal(t, types.StringValue(feedsListTestViewID.String()), first["default_view_id"])
	assert.Equal(t, types.StringValue("defaultCapabilities"), first["capabilities"])
	assert.Equal(t, types.BoolValue(true), first["upstream_enabled"])
	second := elems[1].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("bare"), second["name"])
	assert.Equal(t, types.StringValue(""), second["project_id"], "an organisation-scoped feed has no project")
	assert.True(t, second["upstream_enabled"].IsNull(), "an unreported flag is null, not false")
}

func TestFeedsDataSource_Read_OrganisationWithoutRole(t *testing.T) {
	d, mock := feedsListTestSource(t)
	mock.EXPECT().GetFeeds(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args feedapi.GetFeedsArgs) (*[]feedapi.Feed, error) {
			assert.Nil(t, args.Project, "no project asks for the organisation's feeds")
			assert.Nil(t, args.FeedRole, "no role means no role filter")
			return &[]feedapi.Feed{}, nil
		},
	)
	resp := feedListDSRead(t, d, feedsListTestConfig("", ""))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Feeds.IsNull())
	assert.Empty(t, got.Feeds.Elements())
	assert.Equal(t, "organization", got.ID.ValueString())
}

func TestFeedsDataSource_Read_Error(t *testing.T) {
	d, mock := feedsListTestSource(t)
	mock.EXPECT().GetFeeds(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := feedListDSRead(t, d, feedsListTestConfig("", ""))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestFeedsDataSource_Read_NotFoundIsAnError(t *testing.T) {
	d, mock := feedsListTestSource(t)
	mock.EXPECT().GetFeeds(gomock.Any(), gomock.Any()).Return(nil, feedListDSNotFound())
	resp := feedListDSRead(t, d, feedsListTestConfig(feedsListTestProjectID.String(), ""))
	require.True(t, resp.Diagnostics.HasError(), "a project that does not exist is not an empty list")
}
