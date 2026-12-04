//go:build all || feed

package feed

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func deletedFeedsTestSource(t *testing.T) (*deletedFeedsDataSource, *azdosdkmocks.MockFeedClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockFeedClient(gomock.NewController(t))
	return &deletedFeedsDataSource{client: &client.AggregatedClient{FeedClient: mock, Ctx: context.Background()}}, mock
}

func deletedFeedsTestConfig(project string) deletedFeedsDataSourceModel {
	cfg := deletedFeedsDataSourceModel{ID: types.StringNull(), ProjectID: types.StringNull(), Feeds: types.ListNull(types.ObjectType{AttrTypes: deletedFeedAttrTypes})}
	if project != "" {
		cfg.ProjectID = types.StringValue(project)
	}
	return cfg
}

func TestDeletedFeedsDataSource_Read(t *testing.T) {
	d, mock := deletedFeedsTestSource(t)
	deleted := time.Date(2026, 12, 4, 8, 19, 37, 0, time.UTC)
	purge := deleted.AddDate(0, 0, 30)
	orgFeedID := uuid.MustParse("44444444-4444-4444-4444-444444444444")
	mock.EXPECT().GetFeedsFromRecycleBin(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args feedapi.GetFeedsFromRecycleBinArgs) (*[]feedapi.Feed, error) {
			assert.Equal(t, feedViewTestProjectID.String(), *args.Project)
			return &[]feedapi.Feed{
				{
					Id: &feedViewTestFeedID, Name: converter.String("gone-in-project"), Description: converter.String("d"),
					Project:                      &feedapi.ProjectReference{Id: &feedViewTestProjectID},
					DeletedDate:                  &azuredevops.Time{Time: deleted},
					ScheduledPermanentDeleteDate: &azuredevops.Time{Time: purge},
				},
				{Id: &orgFeedID, Name: converter.String("gone-in-org")},
			}, nil
		},
	)

	resp := feedWP05ReadDataSource(t, d, deletedFeedsTestConfig(feedViewTestProjectID.String()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got deletedFeedsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, feedViewTestProjectID.String(), got.ID.ValueString())

	elems := got.Feeds.Elements()
	require.Len(t, elems, 2)
	first := elems[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("gone-in-project"), first["name"])
	assert.Equal(t, types.StringValue(feedViewTestProjectID.String()), first["project_id"])
	assert.Equal(t, types.StringValue("2026-12-04T08:19:37Z"), first["deleted_date"])
	assert.Equal(t, types.StringValue("2027-01-03T08:19:37Z"), first["scheduled_permanent_delete_date"])
	second := elems[1].(types.Object).Attributes()
	assert.Equal(t, types.StringValue(orgFeedID.String()), second["id"])
	assert.Equal(t, types.StringValue(""), second["project_id"], "an organisation-scoped feed has no project")
}

func TestDeletedFeedsDataSource_Read_EmptyBin(t *testing.T) {
	d, mock := deletedFeedsTestSource(t)
	mock.EXPECT().GetFeedsFromRecycleBin(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args feedapi.GetFeedsFromRecycleBinArgs) (*[]feedapi.Feed, error) {
			assert.Nil(t, args.Project, "no project asks for the organisation's bin")
			return &[]feedapi.Feed{}, nil
		},
	)
	resp := feedWP05ReadDataSource(t, d, deletedFeedsTestConfig(""))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got deletedFeedsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Feeds.IsNull())
	assert.Empty(t, got.Feeds.Elements())
	assert.Equal(t, "organization", got.ID.ValueString())
}

func TestDeletedFeedsDataSource_Read_Error(t *testing.T) {
	d, mock := deletedFeedsTestSource(t)
	mock.EXPECT().GetFeedsFromRecycleBin(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := feedWP05ReadDataSource(t, d, deletedFeedsTestConfig(""))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
