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

func feedGlobalPermissionsTestSource(t *testing.T) (*feedGlobalPermissionsDataSource, *azdosdkmocks.MockFeedClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockFeedClient(gomock.NewController(t))
	return &feedGlobalPermissionsDataSource{client: &client.AggregatedClient{FeedClient: mock, Ctx: context.Background()}}, mock
}

func feedGlobalPermissionsTestConfig() feedGlobalPermissionsDataSourceModel {
	return feedGlobalPermissionsDataSourceModel{
		ID:          types.StringNull(),
		Permissions: types.ListNull(types.ObjectType{AttrTypes: feedGlobalPermissionAttrTypes}),
	}
}

func TestFeedGlobalPermissionsDataSource_Read(t *testing.T) {
	d, mock := feedGlobalPermissionsTestSource(t)
	mock.EXPECT().GetGlobalPermissions(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args feedapi.GetGlobalPermissionsArgs) (*[]feedapi.GlobalPermission, error) {
			assert.True(t, *args.IncludeIds)
			return feedGlobalPermissionTestRows("feedCreator"), nil
		},
	)
	resp := feedWP05ReadDataSource(t, d, feedGlobalPermissionsTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedGlobalPermissionsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "feed-global-permissions", got.ID.ValueString())

	elems := got.Permissions.Elements()
	require.Len(t, elems, 2)
	second := elems[1].(types.Object).Attributes()
	assert.Equal(t, types.StringValue(feedGlobalPermissionTestLegacyDescr), second["identity_descriptor"])
	assert.Equal(t, types.StringValue(feedGlobalPermissionTestIdentityID.String()), second["identity_id"])
	assert.Equal(t, types.StringValue("feedCreator"), second["role"])
}

func TestFeedGlobalPermissionsDataSource_Read_EmptyAndError(t *testing.T) {
	d, mock := feedGlobalPermissionsTestSource(t)
	mock.EXPECT().GetGlobalPermissions(gomock.Any(), gomock.Any()).Return(&[]feedapi.GlobalPermission{}, nil)
	resp := feedWP05ReadDataSource(t, d, feedGlobalPermissionsTestConfig())
	require.False(t, resp.Diagnostics.HasError())
	var got feedGlobalPermissionsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Permissions.IsNull())
	assert.Empty(t, got.Permissions.Elements())

	d, mock = feedGlobalPermissionsTestSource(t)
	mock.EXPECT().GetGlobalPermissions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp = feedWP05ReadDataSource(t, d, feedGlobalPermissionsTestConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
