//go:build all || feed

package feed

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/packagingshared"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pypiapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	feedReadOnlyTestFeedID    = "11111111-1111-1111-1111-111111111111"
	feedReadOnlyTestProjectID = "22222222-2222-2222-2222-222222222222"
	feedReadOnlyTestPackageID = "33333333-3333-3333-3333-333333333333"
	feedReadOnlyTestVersionID = "44444444-4444-4444-4444-444444444444"
)

// feedReadOnlyReadDataSource runs Read of ds with the given configuration
// (attributes not named are null) and returns the response.
func feedReadOnlyReadDataSource(t *testing.T, ds datasource.DataSource, config map[string]any) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)

	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range config {
		values[name] = tftypes.NewValue(objType.AttributeTypes[name], v)
	}
	raw := tftypes.NewValue(objType, values)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw}}, resp)
	return resp
}

func feedReadOnlyTestTime(s string) *azuredevops.Time {
	ts, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &azuredevops.Time{Time: ts}
}

func feedReadOnlyUUIDPtr(s string) *uuid.UUID {
	id := uuid.MustParse(s)
	return &id
}

func feedReadOnlyNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound), Message: converter.String("not found")}
}

func feedReadOnlyRejects(validators []validator.String, value string) bool {
	for _, v := range validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("x"), ConfigValue: types.StringValue(value)}, resp)
		if resp.Diagnostics.HasError() {
			return true
		}
	}
	return false
}

// ── data.betterado_feed_permissions ───────────────────────────────────────────

func feedPermissionsTestDataSource(ctrl *gomock.Controller) (*feedPermissionsDataSource, *azdosdkmocks.MockFeedClient) {
	fc := azdosdkmocks.NewMockFeedClient(ctrl)
	return &feedPermissionsDataSource{client: &client.AggregatedClient{FeedClient: fc, Ctx: context.Background()}}, fc
}

func TestUnitFeedPermissionsDataSource_ListsPermissionsAndPassesFilters(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	ds, fc := feedPermissionsTestDataSource(ctrl)

	reader, admin := feedapi.FeedRoleValues.Reader, feedapi.FeedRoleValues.Administrator
	fc.EXPECT().GetFeedPermissions(gomock.Any(), feedapi.GetFeedPermissionsArgs{
		FeedId:                      converter.String("my-feed"),
		Project:                     converter.String(feedReadOnlyTestProjectID),
		IncludeIds:                  converter.Bool(true),
		ExcludeInheritedPermissions: converter.Bool(true),
		IdentityDescriptor:          converter.String("vssgp.abc"),
		IncludeDeletedFeeds:         converter.Bool(false),
	}).Return(&[]feedapi.FeedPermission{
		{IdentityDescriptor: converter.String("vssgp.abc"), IdentityId: feedReadOnlyUUIDPtr(feedReadOnlyTestPackageID), DisplayName: converter.String("[proj]\\Readers"), Role: &reader, IsInheritedRole: converter.Bool(false)},
		{IdentityDescriptor: converter.String("vssgp.def"), Role: &admin, IsInheritedRole: converter.Bool(true)},
	}, nil)

	resp := feedReadOnlyReadDataSource(t, ds, map[string]any{
		"feed_id":                       "my-feed",
		"project_id":                    feedReadOnlyTestProjectID,
		"include_ids":                   true,
		"exclude_inherited_permissions": true,
		"identity_descriptor":           "vssgp.abc",
		"include_deleted_feeds":         false,
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model feedPermissionsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, feedReadOnlyTestProjectID+"/my-feed", model.ID.ValueString())
	var entries []feedPermissionsEntryModel
	require.False(t, model.Permissions.ElementsAs(context.Background(), &entries, false).HasError())
	require.Len(t, entries, 2)
	assert.Equal(t, "vssgp.abc", entries[0].IdentityDescriptor.ValueString())
	assert.Equal(t, feedReadOnlyTestPackageID, entries[0].IdentityID.ValueString())
	assert.Equal(t, "reader", entries[0].Role.ValueString())
	assert.False(t, entries[0].IsInheritedRole.ValueBool())
	assert.True(t, entries[1].IdentityID.IsNull(), "no identity id unless include_ids is set")
	assert.True(t, entries[1].IsInheritedRole.ValueBool())
	assert.Equal(t, "administrator", entries[1].Role.ValueString())
}

func TestUnitFeedPermissionsDataSource_OrganisationFeedWithNoFiltersSendsNone(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	ds, fc := feedPermissionsTestDataSource(ctrl)
	fc.EXPECT().GetFeedPermissions(gomock.Any(), feedapi.GetFeedPermissionsArgs{FeedId: converter.String("my-feed")}).
		Return(&[]feedapi.FeedPermission{}, nil)

	resp := feedReadOnlyReadDataSource(t, ds, map[string]any{"feed_id": "my-feed"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model feedPermissionsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "my-feed", model.ID.ValueString())
	assert.False(t, model.Permissions.IsNull(), "no permissions is an empty list, not null")
	assert.Empty(t, model.Permissions.Elements())
}

func TestUnitFeedPermissionsDataSource_ReportsServiceErrors(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	ds, fc := feedPermissionsTestDataSource(ctrl)
	fc.EXPECT().GetFeedPermissions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := feedReadOnlyReadDataSource(t, ds, map[string]any{"feed_id": "my-feed"})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitFeedPermissionsDataSource_WithoutAClientIsAnError(t *testing.T) {
	resp := feedReadOnlyReadDataSource(t, &feedPermissionsDataSource{}, map[string]any{"feed_id": "my-feed"})
	require.True(t, resp.Diagnostics.HasError())
}

// ── data.betterado_feed_pypi_package_version ──────────────────────────────────

type feedPyPiFakeClient struct {
	pkg  *pypiapi.Package
	err  error
	args []pypiapi.GetPackageVersionArgs
}

func (f *feedPyPiFakeClient) GetPackageVersion(_ context.Context, a pypiapi.GetPackageVersionArgs) (*pypiapi.Package, error) {
	f.args = append(f.args, a)
	return f.pkg, f.err
}

func feedPyPiTestDataSource(fake *feedPyPiFakeClient) *feedPyPiPackageVersionDataSource {
	return &feedPyPiPackageVersionDataSource{client: &client.AggregatedClient{FeedPyPiClient: fake, Ctx: context.Background()}}
}

func TestUnitFeedPyPiPackageVersionDataSource_ReadsTheVersionState(t *testing.T) {
	public := packagingshared.PackagingSourceTypeValues.Public
	fake := &feedPyPiFakeClient{pkg: &pypiapi.Package{
		Id:                     converter.String("demo"),
		Name:                   converter.String("demo"),
		Version:                converter.String("1.2.3"),
		DeletedDate:            feedReadOnlyTestTime("2026-01-02T03:04:05Z"),
		PermanentlyDeletedDate: feedReadOnlyTestTime("2026-02-02T03:04:05Z"),
		SourceChain: &[]packagingshared.UpstreamSourceInfo{
			{Id: feedReadOnlyUUIDPtr(feedReadOnlyTestPackageID), Name: converter.String("PyPI"), Location: converter.String("https://pypi.org/"), DisplayLocation: converter.String("pypi.org"), SourceType: &public},
		},
	}}
	resp := feedReadOnlyReadDataSource(t, feedPyPiTestDataSource(fake), map[string]any{
		"feed_id": "my-feed", "project_id": feedReadOnlyTestProjectID, "package_name": "demo", "package_version": "1.2.3", "show_deleted": true,
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.args, 1)
	assert.Equal(t, "my-feed", *fake.args[0].FeedId)
	assert.Equal(t, feedReadOnlyTestProjectID, *fake.args[0].Project)
	assert.Equal(t, "demo", *fake.args[0].PackageName)
	assert.Equal(t, "1.2.3", *fake.args[0].PackageVersion)
	assert.True(t, *fake.args[0].ShowDeleted)

	var model feedPyPiPackageVersionModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, feedReadOnlyTestProjectID+"/my-feed/demo/1.2.3", model.ID.ValueString())
	assert.Equal(t, "demo", model.PackageID.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", model.DeletedDate.ValueString())
	assert.Equal(t, "2026-02-02T03:04:05Z", model.PermanentlyDeletedDate.ValueString())
	var chain []feedReadOnlySourceChainModel
	require.False(t, model.SourceChain.ElementsAs(context.Background(), &chain, false).HasError())
	require.Len(t, chain, 1)
	assert.Equal(t, "PyPI", chain[0].Name.ValueString())
	assert.Equal(t, "public", chain[0].SourceType.ValueString())
}

func TestUnitFeedPyPiPackageVersionDataSource_LiveVersionHasNoDatesAndNoChain(t *testing.T) {
	fake := &feedPyPiFakeClient{pkg: &pypiapi.Package{Id: converter.String("demo"), Version: converter.String("1.2.3")}}
	resp := feedReadOnlyReadDataSource(t, feedPyPiTestDataSource(fake), map[string]any{
		"feed_id": "my-feed", "package_name": "demo", "package_version": "1.2.3",
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Nil(t, fake.args[0].Project, "an organisation feed sends no project")
	assert.Nil(t, fake.args[0].ShowDeleted, "show_deleted unset leaves the service default")

	var model feedPyPiPackageVersionModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "my-feed/demo/1.2.3", model.ID.ValueString())
	assert.True(t, model.DeletedDate.IsNull())
	assert.True(t, model.PermanentlyDeletedDate.IsNull())
	assert.False(t, model.SourceChain.IsNull())
	assert.Empty(t, model.SourceChain.Elements())
}

func TestUnitFeedPyPiPackageVersionDataSource_ReportsServiceErrors(t *testing.T) {
	for name, err := range map[string]error{"not found": feedReadOnlyNotFound(), "other": errors.New("boom")} {
		t.Run(name, func(t *testing.T) {
			resp := feedReadOnlyReadDataSource(t, feedPyPiTestDataSource(&feedPyPiFakeClient{err: err}), map[string]any{
				"feed_id": "my-feed", "package_name": "demo", "package_version": "1.2.3",
			})
			require.True(t, resp.Diagnostics.HasError(), "a missing version is an error, not an empty result")
		})
	}
}

func TestUnitFeedPyPiPackageVersionDataSource_WithoutAClientIsAnError(t *testing.T) {
	resp := feedReadOnlyReadDataSource(t, &feedPyPiPackageVersionDataSource{}, map[string]any{
		"feed_id": "my-feed", "package_name": "demo", "package_version": "1.2.3",
	})
	require.True(t, resp.Diagnostics.HasError())
}

// ── recycle bin data sources ──────────────────────────────────────────────────

func feedRecycleBinTestClient(ctrl *gomock.Controller) (*client.AggregatedClient, *azdosdkmocks.MockFeedClient) {
	fc := azdosdkmocks.NewMockFeedClient(ctrl)
	return &client.AggregatedClient{FeedClient: fc, Ctx: context.Background()}, fc
}

func feedRecycleBinTestVersion() feedapi.RecycleBinPackageVersion {
	release := feedapi.FeedViewTypeValues.Release
	private := feedapi.FeedVisibilityValues.Private
	public := feedapi.UpstreamSourceTypeValues.Public
	return feedapi.RecycleBinPackageVersion{
		Id:                           feedReadOnlyUUIDPtr(feedReadOnlyTestVersionID),
		Version:                      converter.String("1.2.3"),
		NormalizedVersion:            converter.String("1.2.3"),
		Author:                       converter.String("someone"),
		Description:                  converter.String("a description"),
		Summary:                      converter.String("a summary"),
		IsLatest:                     converter.Bool(true),
		IsListed:                     converter.Bool(false),
		IsDeleted:                    converter.Bool(true),
		PublishDate:                  feedReadOnlyTestTime("2026-01-01T00:00:00Z"),
		DeletedDate:                  feedReadOnlyTestTime("2026-01-02T00:00:00Z"),
		ScheduledPermanentDeleteDate: feedReadOnlyTestTime("2026-02-01T00:00:00Z"),
		DirectUpstreamSourceId:       feedReadOnlyUUIDPtr(feedReadOnlyTestFeedID),
		Tags:                         &[]string{"a", "b"},
		Views:                        &[]feedapi.FeedView{{Id: feedReadOnlyUUIDPtr(feedReadOnlyTestFeedID), Name: converter.String("Release"), Type: &release, Visibility: &private}},
		SourceChain:                  &[]feedapi.UpstreamSource{{Id: feedReadOnlyUUIDPtr(feedReadOnlyTestFeedID), Name: converter.String("npmjs"), UpstreamSourceType: &public}},
	}
}

func TestUnitFeedRecycleBinPackageVersionDataSource_ReadsTheDeletedVersion(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	agg, fc := feedRecycleBinTestClient(ctrl)
	pkgID, verID := uuid.MustParse(feedReadOnlyTestPackageID), uuid.MustParse(feedReadOnlyTestVersionID)
	version := feedRecycleBinTestVersion()
	fc.EXPECT().GetRecycleBinPackageVersion(gomock.Any(), feedapi.GetRecycleBinPackageVersionArgs{
		FeedId: converter.String("my-feed"), Project: converter.String(feedReadOnlyTestProjectID), PackageId: &pkgID, PackageVersionId: &verID,
	}).Return(&version, nil)

	resp := feedReadOnlyReadDataSource(t, &feedRecycleBinPackageVersionDataSource{client: agg}, map[string]any{
		"feed_id": "my-feed", "project_id": feedReadOnlyTestProjectID, "package_id": feedReadOnlyTestPackageID, "package_version_id": feedReadOnlyTestVersionID,
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model feedRecycleBinPackageVersionDSModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, feedReadOnlyTestProjectID+"/my-feed/"+feedReadOnlyTestPackageID+"/"+feedReadOnlyTestVersionID, model.ID.ValueString())
	assert.Equal(t, "1.2.3", model.Version.ValueString())
	assert.Equal(t, "someone", model.Author.ValueString())
	assert.True(t, model.IsDeleted.ValueBool())
	assert.False(t, model.IsListed.ValueBool())
	assert.Equal(t, "2026-01-02T00:00:00Z", model.DeletedDate.ValueString())
	assert.Equal(t, "2026-02-01T00:00:00Z", model.ScheduledPermanentDeleteDate.ValueString())
	assert.Equal(t, feedReadOnlyTestFeedID, model.DirectUpstreamSourceID.ValueString())
	var tags []string
	require.False(t, model.Tags.ElementsAs(context.Background(), &tags, false).HasError())
	assert.Equal(t, []string{"a", "b"}, tags)
	var views []feedRecycleBinViewModel
	require.False(t, model.Views.ElementsAs(context.Background(), &views, false).HasError())
	require.Len(t, views, 1)
	assert.Equal(t, "Release", views[0].Name.ValueString())
	assert.Equal(t, "release", views[0].Type.ValueString())
	assert.Equal(t, "private", views[0].Visibility.ValueString())
	var chain []feedReadOnlySourceChainModel
	require.False(t, model.SourceChain.ElementsAs(context.Background(), &chain, false).HasError())
	require.Len(t, chain, 1)
	assert.Equal(t, "public", chain[0].SourceType.ValueString())
}

func TestUnitFeedRecycleBinPackageVersionDataSource_NotInTheBinIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	agg, fc := feedRecycleBinTestClient(ctrl)
	fc.EXPECT().GetRecycleBinPackageVersion(gomock.Any(), gomock.Any()).Return(nil, feedReadOnlyNotFound())

	resp := feedReadOnlyReadDataSource(t, &feedRecycleBinPackageVersionDataSource{client: agg}, map[string]any{
		"feed_id": "my-feed", "package_id": feedReadOnlyTestPackageID, "package_version_id": feedReadOnlyTestVersionID,
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Not found in the recycle bin", resp.Diagnostics.Errors()[0].Summary())
}

func TestUnitFeedRecycleBinPackageVersionsDataSource_ListsEveryDeletedVersion(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	agg, fc := feedRecycleBinTestClient(ctrl)
	pkgID := uuid.MustParse(feedReadOnlyTestPackageID)
	first, second := feedRecycleBinTestVersion(), feedapi.RecycleBinPackageVersion{Id: feedReadOnlyUUIDPtr(feedReadOnlyTestPackageID), Version: converter.String("2.0.0")}
	fc.EXPECT().GetRecycleBinPackageVersions(gomock.Any(), feedapi.GetRecycleBinPackageVersionsArgs{
		FeedId: converter.String("my-feed"), PackageId: &pkgID,
	}).Return(&[]feedapi.RecycleBinPackageVersion{first, second}, nil)

	resp := feedReadOnlyReadDataSource(t, &feedRecycleBinPackageVersionsDataSource{client: agg}, map[string]any{
		"feed_id": "my-feed", "package_id": feedReadOnlyTestPackageID,
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model feedRecycleBinPackageVersionsDSModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "my-feed/"+feedReadOnlyTestPackageID, model.ID.ValueString())
	var versions []feedRecycleBinVersionModel
	require.False(t, model.Versions.ElementsAs(context.Background(), &versions, false).HasError())
	require.Len(t, versions, 2)
	assert.Equal(t, feedReadOnlyTestVersionID, versions[0].ID.ValueString())
	assert.Equal(t, "2026-02-01T00:00:00Z", versions[0].ScheduledPermanentDeleteDate.ValueString())
	assert.Equal(t, "2.0.0", versions[1].Version.ValueString())
	assert.True(t, versions[1].ScheduledPermanentDeleteDate.IsNull())
	assert.Empty(t, versions[1].Tags.Elements(), "no tags is an empty list")
}

func TestUnitFeedRecycleBinPackageVersionsDataSource_EmptyBinIsAnEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	agg, fc := feedRecycleBinTestClient(ctrl)
	fc.EXPECT().GetRecycleBinPackageVersions(gomock.Any(), gomock.Any()).Return(&[]feedapi.RecycleBinPackageVersion{}, nil)

	resp := feedReadOnlyReadDataSource(t, &feedRecycleBinPackageVersionsDataSource{client: agg}, map[string]any{
		"feed_id": "my-feed", "package_id": feedReadOnlyTestPackageID,
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model feedRecycleBinPackageVersionsDSModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.Versions.IsNull())
	assert.Empty(t, model.Versions.Elements())
}

func TestUnitFeedRecycleBinPackageDataSource_ReadsThePackage(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	agg, fc := feedRecycleBinTestClient(ctrl)
	pkgID := uuid.MustParse(feedReadOnlyTestPackageID)
	fc.EXPECT().GetRecycleBinPackage(gomock.Any(), feedapi.GetRecycleBinPackageArgs{
		FeedId: converter.String("my-feed"), Project: converter.String(feedReadOnlyTestProjectID), PackageId: &pkgID,
	}).Return(&feedapi.Package{
		Id:             &pkgID,
		Name:           converter.String("demo"),
		NormalizedName: converter.String("demo"),
		ProtocolType:   converter.String("PyPi"),
		Versions: &[]feedapi.MinimalPackageVersion{{
			Id: feedReadOnlyUUIDPtr(feedReadOnlyTestVersionID), Version: converter.String("1.2.3"), NormalizedVersion: converter.String("1.2.3"),
			PackageDescription: converter.String("d"), IsLatest: converter.Bool(true), IsDeleted: converter.Bool(true),
			PublishDate: feedReadOnlyTestTime("2026-01-01T00:00:00Z"),
		}},
	}, nil)

	resp := feedReadOnlyReadDataSource(t, &feedRecycleBinPackageDataSource{client: agg}, map[string]any{
		"feed_id": "my-feed", "project_id": feedReadOnlyTestProjectID, "package_id": feedReadOnlyTestPackageID,
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model feedRecycleBinPackageDSModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, feedReadOnlyTestProjectID+"/my-feed/"+feedReadOnlyTestPackageID, model.ID.ValueString())
	assert.Equal(t, "demo", model.Name.ValueString())
	assert.Equal(t, "PyPi", model.ProtocolType.ValueString())
	var versions []feedRecycleBinPackageVersionEntry
	require.False(t, model.Versions.ElementsAs(context.Background(), &versions, false).HasError())
	require.Len(t, versions, 1)
	assert.Equal(t, feedReadOnlyTestVersionID, versions[0].ID.ValueString())
	assert.True(t, versions[0].IsDeleted.ValueBool())
	assert.True(t, versions[0].IsListed.IsNull(), "an unreported flag is null, not false")
	assert.Equal(t, "2026-01-01T00:00:00Z", versions[0].PublishDate.ValueString())
}

func TestUnitFeedRecycleBinPackageDataSource_ErrorsAreReported(t *testing.T) {
	for name, tc := range map[string]struct {
		err     error
		summary string
	}{
		"not found": {feedReadOnlyNotFound(), "Not found in the recycle bin"},
		"other":     {errors.New("boom"), "Error reading the recycle bin"},
	} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()
			agg, fc := feedRecycleBinTestClient(ctrl)
			fc.EXPECT().GetRecycleBinPackage(gomock.Any(), gomock.Any()).Return(nil, tc.err)
			resp := feedReadOnlyReadDataSource(t, &feedRecycleBinPackageDataSource{client: agg}, map[string]any{
				"feed_id": "my-feed", "package_id": feedReadOnlyTestPackageID,
			})
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, tc.summary, resp.Diagnostics.Errors()[0].Summary())
		})
	}
}

func TestUnitFeedRecycleBinDataSources_WithoutAClientAreErrors(t *testing.T) {
	cfg := map[string]any{"feed_id": "my-feed", "package_id": feedReadOnlyTestPackageID, "package_version_id": feedReadOnlyTestVersionID}
	for name, ds := range map[string]datasource.DataSource{
		"package":  &feedRecycleBinPackageDataSource{},
		"version":  &feedRecycleBinPackageVersionDataSource{},
		"versions": &feedRecycleBinPackageVersionsDataSource{},
	} {
		t.Run(name, func(t *testing.T) {
			// the config carries attributes a given data source lacks: keep only its own
			var schemaResp datasource.SchemaResponse
			ds.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
			own := map[string]any{}
			for k, v := range cfg {
				if _, ok := schemaResp.Schema.Attributes[k]; ok {
					own[k] = v
				}
			}
			resp := feedReadOnlyReadDataSource(t, ds, own)
			require.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestUnitFeedRecycleBinDataSources_IDsMustBeUUIDs(t *testing.T) {
	for name, ds := range map[string]datasource.DataSource{
		"package":  NewFeedRecycleBinPackageDataSource(),
		"version":  NewFeedRecycleBinPackageVersionDataSource(),
		"versions": NewFeedRecycleBinPackageVersionsDataSource(),
	} {
		t.Run(name, func(t *testing.T) {
			var resp datasource.SchemaResponse
			ds.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
			for _, attribute := range []string{"package_id", "project_id", "package_version_id"} {
				attr, ok := resp.Schema.Attributes[attribute]
				if !ok {
					continue
				}
				validators := feedReadOnlyStringValidators(t, attr)
				assert.False(t, feedReadOnlyRejects(validators, feedReadOnlyTestPackageID), attribute)
				assert.True(t, feedReadOnlyRejects(validators, "demo"), "%s must reject a name", attribute)
			}
		})
	}
}

func feedReadOnlyStringValidators(t *testing.T, attribute any) []validator.String {
	t.Helper()
	type withValidators interface{ StringValidators() []validator.String }
	v, ok := attribute.(withValidators)
	require.True(t, ok, "%T carries string validators", attribute)
	return v.StringValidators()
}
