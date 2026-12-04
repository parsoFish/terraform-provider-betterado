//go:build all || feed

package feed

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func feedDataSourceTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewFeedDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() diagnostics: %v", resp.Diagnostics)
	return resp.Schema
}

func feedDataSourceTestRead(t *testing.T, mock *azdosdkmocks.MockFeedClient, config feedDataSourceModel) *datasource.ReadResponse {
	t.Helper()
	s := feedDataSourceTestSchema(t)
	cfg := tfsdk.Config{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &config).HasError())
	cfg.Raw = state.Raw

	d := &feedDataSource{client: &client.AggregatedClient{FeedClient: mock, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: state.Raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp
}

// feedDataSourceTestConfig is a data source configuration with every
// attribute the practitioner does not set left unknown-free (null).
func feedDataSourceTestConfig() feedDataSourceModel {
	return feedDataSourceModel{
		ID:                         types.StringNull(),
		Name:                       types.StringNull(),
		FeedID:                     types.StringNull(),
		ProjectID:                  types.StringNull(),
		Description:                types.StringNull(),
		BadgesEnabled:              types.BoolNull(),
		Capabilities:               types.StringNull(),
		DefaultViewID:              types.StringNull(),
		DeletedDate:                types.StringNull(),
		FullyQualifiedID:           types.StringNull(),
		FullyQualifiedName:         types.StringNull(),
		HideDeletedPackageVersions: types.BoolNull(),
		IsEnabled:                  types.BoolNull(),
		IsReadOnly:                 types.BoolNull(),
		PermanentDeletedDate:       types.StringNull(),
	}
}

func TestFeedDataSource_Read_ExposesTheFeedFields(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockFeedClient(ctrl)

	api := feedTestAPIFeed("my-feed")
	api.Description = converter.String("a description")
	api.BadgesEnabled = converter.Bool(true)
	api.HideDeletedPackageVersions = converter.Bool(true)
	api.IsReadOnly = converter.Bool(true)
	api.DeletedDate = &azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	api.PermanentDeletedDate = &azuredevops.Time{Time: time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)}
	mock.EXPECT().GetFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.GetFeedArgs) (*feedapi.Feed, error) {
		assert.Equal(t, "my-feed", *args.FeedId)
		return api, nil
	})

	cfg := feedDataSourceTestConfig()
	cfg.Name = types.StringValue("my-feed")
	resp := feedDataSourceTestRead(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got feedDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, feedTestID.String(), got.ID.ValueString())
	assert.Equal(t, feedTestID.String(), got.FeedID.ValueString())
	assert.Equal(t, "my-feed", got.Name.ValueString())
	assert.True(t, got.ProjectID.IsNull())
	assert.Equal(t, "a description", got.Description.ValueString())
	assert.True(t, got.BadgesEnabled.ValueBool())
	assert.True(t, got.HideDeletedPackageVersions.ValueBool())
	assert.True(t, got.IsEnabled.ValueBool())
	assert.True(t, got.IsReadOnly.ValueBool())
	assert.Equal(t, "defaultCapabilities", got.Capabilities.ValueString())
	assert.Equal(t, feedTestViewID.String(), got.DefaultViewID.ValueString())
	assert.Equal(t, feedTestID.String(), got.FullyQualifiedID.ValueString())
	assert.Equal(t, "my-feed", got.FullyQualifiedName.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", got.DeletedDate.ValueString())
	assert.Equal(t, "2026-02-03T04:05:06Z", got.PermanentDeletedDate.ValueString())
}

func TestFeedDataSource_Read_AbsentOptionalFieldsAreNull(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockFeedClient(ctrl)

	api := feedTestAPIFeed("plain")
	api.DefaultViewId = nil
	api.Capabilities = nil
	api.IsEnabled = nil // the service omits a flag that is false
	mock.EXPECT().GetFeed(gomock.Any(), gomock.Any()).Return(api, nil)

	cfg := feedDataSourceTestConfig()
	cfg.FeedID = types.StringValue(feedTestID.String())
	resp := feedDataSourceTestRead(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got feedDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.Description.IsNull())
	assert.True(t, got.DefaultViewID.IsNull())
	assert.True(t, got.Capabilities.IsNull())
	assert.True(t, got.DeletedDate.IsNull())
	assert.True(t, got.PermanentDeletedDate.IsNull())
	assert.False(t, got.IsEnabled.IsNull())
	assert.False(t, got.IsEnabled.ValueBool())
	assert.False(t, got.BadgesEnabled.ValueBool())
}

func TestFeedDataSource_Read_ProjectFeedKeepsTheProject(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockFeedClient(ctrl)

	api := feedTestAPIFeed("scoped")
	api.Project = &feedapi.ProjectReference{Id: &feedTestProject}
	mock.EXPECT().GetFeed(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args feedapi.GetFeedArgs) (*feedapi.Feed, error) {
		assert.Equal(t, feedTestProject.String(), *args.Project)
		return api, nil
	})

	cfg := feedDataSourceTestConfig()
	cfg.Name = types.StringValue("scoped")
	cfg.ProjectID = types.StringValue(feedTestProject.String())
	resp := feedDataSourceTestRead(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got feedDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, feedTestProject.String(), got.ProjectID.ValueString())
}

// A feed that does not exist must fail the read: leaving the state empty gave
// a data source with a null id and feed_id and no error.
func TestFeedDataSource_Read_NotFoundIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockFeedClient(ctrl)
	mock.EXPECT().GetFeed(gomock.Any(), gomock.Any()).Return(nil, feedTestNotFound())

	cfg := feedDataSourceTestConfig()
	cfg.Name = types.StringValue("no-such-feed")
	resp := feedDataSourceTestRead(t, mock, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no-such-feed")
}

func TestFeedDataSource_Read_NilFeedIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockFeedClient(ctrl)
	mock.EXPECT().GetFeed(gomock.Any(), gomock.Any()).Return(nil, nil)

	cfg := feedDataSourceTestConfig()
	cfg.Name = types.StringValue("empty")
	resp := feedDataSourceTestRead(t, mock, cfg)
	require.True(t, resp.Diagnostics.HasError())
}

func TestFeedDataSource_Read_OtherErrorsAreReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockFeedClient(ctrl)
	mock.EXPECT().GetFeed(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(503), Message: converter.String("unavailable")})

	cfg := feedDataSourceTestConfig()
	cfg.Name = types.StringValue("x")
	resp := feedDataSourceTestRead(t, mock, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Error reading feed")
}

func TestFeedDataSource_Schema_NewAttributesAreComputed(t *testing.T) {
	s := feedDataSourceTestSchema(t)
	for _, name := range []string{
		"description", "badges_enabled", "capabilities", "default_view_id", "deleted_date",
		"fully_qualified_id", "fully_qualified_name", "hide_deleted_package_versions",
		"is_enabled", "is_read_only", "permanent_deleted_date",
	} {
		a, ok := s.Attributes[name]
		require.True(t, ok, "attribute %s", name)
		assert.True(t, a.IsComputed(), name)
		assert.False(t, a.IsRequired(), name)
		assert.False(t, a.IsOptional(), name)
	}
}
