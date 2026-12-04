//go:build all || feed

package feed

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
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

func feedPackageTestDataSource(t *testing.T) (*feedPackageDataSource, *azdosdkmocks.MockFeedClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockFeedClient(gomock.NewController(t))
	return &feedPackageDataSource{client: &client.AggregatedClient{FeedClient: mock, Ctx: context.Background()}}, mock
}

func feedPackageTestPackage() *feedapi.Package {
	id := uuid.MustParse(feedPackageTestPackageID)
	versionID := uuid.MustParse("44444444-4444-4444-4444-444444444444")
	viewID := uuid.MustParse("55555555-5555-5555-5555-555555555555")
	view := feedapi.FeedViewTypeValues.Release
	visibility := feedapi.FeedVisibilityValues.Private
	published := azuredevops.Time{Time: time.Date(2026, 12, 4, 8, 30, 0, 0, time.UTC)}
	return &feedapi.Package{
		Id:             &id,
		Name:           converter.String("Left-Pad"),
		NormalizedName: converter.String("left-pad"),
		ProtocolType:   converter.String("Npm"),
		IsCached:       converter.Bool(false),
		Url:            converter.String("https://feeds.example/pkg"),
		Versions: &[]feedapi.MinimalPackageVersion{{
			Id:                &versionID,
			Version:           converter.String("1.0.0"),
			NormalizedVersion: converter.String("1.0.0"),
			IsLatest:          converter.Bool(true),
			IsDeleted:         converter.Bool(false),
			PublishDate:       &published,
			Views:             &[]feedapi.FeedView{{Id: &viewID, Name: converter.String("Release"), Type: &view, Visibility: &visibility}},
		}},
	}
}

func feedPackageHTTPError(status int) error {
	return azuredevops.WrappedError{StatusCode: converter.Int(status), Message: converter.String("service said no")}
}

func TestUnitFeedPackage_Read_ByIDMapsPackageAndVersions(t *testing.T) {
	ds, mock := feedPackageTestDataSource(t)
	mock.EXPECT().GetPackage(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a feedapi.GetPackageArgs) (*feedapi.Package, error) {
		assert.Equal(t, feedPackageTestFeedID, *a.FeedId)
		assert.Equal(t, feedPackageTestPackageID, *a.PackageId)
		assert.Equal(t, feedPackageTestProjectID, *a.Project)
		assert.True(t, *a.IncludeAllVersions)
		assert.Nil(t, a.IncludeDeleted, "an unset flag is left to the service default")
		return feedPackageTestPackage(), nil
	})

	resp := feedPackageReadDataSource(t, ds, map[string]any{
		"feed_id": feedPackageTestFeedID, "project_id": feedPackageTestProjectID,
		"package_id": feedPackageTestPackageID, "include_all_versions": true,
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var m feedPackageModel
	require.False(t, resp.State.Get(context.Background(), &m).HasError())
	assert.Equal(t, feedPackageTestPackageID, m.ID.ValueString())
	assert.Equal(t, feedPackageTestPackageID, m.PackageID.ValueString())
	assert.Equal(t, "Left-Pad", m.Name.ValueString())
	assert.Equal(t, "left-pad", m.NormalizedName.ValueString())
	assert.Equal(t, "Npm", m.ProtocolType.ValueString(), "reported from the package when not configured")
	assert.False(t, m.IsCached.ValueBool())
	assert.Equal(t, "https://feeds.example/pkg", m.URL.ValueString())

	var versions []feedPackageVersionEntryModel
	require.False(t, m.Versions.ElementsAs(context.Background(), &versions, false).HasError())
	require.Len(t, versions, 1)
	assert.Equal(t, "1.0.0", versions[0].Version.ValueString())
	assert.True(t, versions[0].IsLatest.ValueBool())
	assert.True(t, versions[0].IsListed.IsNull(), "NuGet-only flag is null for npm")
	assert.Equal(t, "2026-12-04T08:30:00Z", versions[0].PublishDate.ValueString())
	var views []feedPackageViewEntryModel
	require.False(t, versions[0].Views.ElementsAs(context.Background(), &views, false).HasError())
	require.Len(t, views, 1)
	assert.Equal(t, "Release", views[0].Name.ValueString())
	assert.Equal(t, "release", views[0].Type.ValueString())
	assert.Equal(t, "private", views[0].Visibility.ValueString())
}

func TestUnitFeedPackage_Read_ByNameFindsTheExactMatchOfTheProtocol(t *testing.T) {
	ds, mock := feedPackageTestDataSource(t)
	other, want := uuid.MustParse("66666666-6666-6666-6666-666666666666"), uuid.MustParse(feedPackageTestPackageID)
	mock.EXPECT().GetPackages(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a feedapi.GetPackagesArgs) (*[]feedapi.Package, error) {
		assert.Equal(t, "npm", *a.ProtocolType)
		assert.Equal(t, "left-pad", *a.PackageNameQuery)
		assert.Nil(t, a.Project, "an organisation feed sends no project")
		return &[]feedapi.Package{
			{Id: &other, Name: converter.String("left-pad-extra"), NormalizedName: converter.String("left-pad-extra")},
			{Id: &want, Name: converter.String("Left-Pad"), NormalizedName: converter.String("left-pad")},
		}, nil
	})
	mock.EXPECT().GetPackage(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a feedapi.GetPackageArgs) (*feedapi.Package, error) {
		assert.Equal(t, feedPackageTestPackageID, *a.PackageId)
		return feedPackageTestPackage(), nil
	})

	resp := feedPackageReadDataSource(t, ds, map[string]any{
		"feed_id": feedPackageTestFeedID, "package_name": "left-pad", "protocol_type": "npm",
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var m feedPackageModel
	require.False(t, resp.State.Get(context.Background(), &m).HasError())
	assert.Equal(t, feedPackageTestPackageID, m.PackageID.ValueString())
	assert.Equal(t, "npm", m.ProtocolType.ValueString(), "a configured protocol is kept as written")
	assert.Equal(t, "left-pad", m.PackageName.ValueString())
}

func TestUnitFeedPackage_Read_ByNameErrors(t *testing.T) {
	a, b := uuid.MustParse(feedPackageTestPackageID), uuid.MustParse("66666666-6666-6666-6666-666666666666")
	cases := map[string]struct {
		list    *[]feedapi.Package
		err     error
		message string
	}{
		"no exact match": {list: &[]feedapi.Package{{Id: &a, Name: converter.String("left-pad-extra")}}, message: "no npm package named"},
		"empty list":     {list: &[]feedapi.Package{}, message: "no npm package named"},
		"ambiguous":      {list: &[]feedapi.Package{{Id: &a, Name: converter.String("left-pad")}, {Id: &b, Name: converter.String("LEFT-PAD")}}, message: "2 npm packages named"},
		"service error":  {err: errors.New("boom"), message: "boom"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ds, mock := feedPackageTestDataSource(t)
			mock.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(tc.list, tc.err)
			resp := feedPackageReadDataSource(t, ds, map[string]any{
				"feed_id": feedPackageTestFeedID, "package_name": "left-pad", "protocol_type": "npm",
			})
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.message)
		})
	}
}

func TestUnitFeedPackage_Read_AMissingPackageIsAnErrorNotEmptyState(t *testing.T) {
	for name, err := range map[string]error{"404": feedPackageHTTPError(404), "500": feedPackageHTTPError(500)} {
		t.Run(name, func(t *testing.T) {
			ds, mock := feedPackageTestDataSource(t)
			mock.EXPECT().GetPackage(gomock.Any(), gomock.Any()).Return(nil, err)
			resp := feedPackageReadDataSource(t, ds, map[string]any{"feed_id": feedPackageTestFeedID, "package_id": feedPackageTestPackageID})
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "service said no")
		})
	}
}

func TestUnitFeedPackage_Read_NilPackageIsAnError(t *testing.T) {
	ds, mock := feedPackageTestDataSource(t)
	mock.EXPECT().GetPackage(gomock.Any(), gomock.Any()).Return(nil, nil)
	resp := feedPackageReadDataSource(t, ds, map[string]any{"feed_id": feedPackageTestFeedID, "package_id": feedPackageTestPackageID})
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitFeedPackage_ConfigValidators_ExactlyOneOfIDAndName(t *testing.T) {
	ds := NewFeedPackageDataSource()
	validators := ds.(datasource.DataSourceWithConfigValidators).ConfigValidators(context.Background())
	require.NotEmpty(t, validators)

	validate := func(values map[string]any) bool {
		cfg, _ := feedPackageDataSourceConfig(t, ds, values)
		resp := &datasource.ValidateConfigResponse{}
		for _, v := range validators {
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: cfg}, resp)
		}
		return resp.Diagnostics.HasError()
	}
	base := map[string]any{"feed_id": feedPackageTestFeedID}
	with := func(extra map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range base {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	assert.True(t, validate(base), "neither set")
	assert.False(t, validate(with(map[string]any{"package_id": feedPackageTestPackageID})))
	assert.False(t, validate(with(map[string]any{"package_name": "x", "protocol_type": "npm"})))
	assert.True(t, validate(with(map[string]any{"package_id": feedPackageTestPackageID, "package_name": "x"})), "both set")
}

func TestUnitFeedPackage_Schema_NameNeedsAProtocolAndIDRefusesOne(t *testing.T) {
	ds := NewFeedPackageDataSource()
	// failed runs the attribute's own validators against a whole config.
	failed := func(attrName string, values map[string]any) bool {
		cfg, s := feedPackageDataSourceConfig(t, ds, values)
		attr, ok := s.Attributes[attrName].(dsschema.StringAttribute)
		require.True(t, ok)
		for _, v := range attr.Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{
				Path: path.Root(attrName), PathExpression: path.MatchRoot(attrName),
				Config: cfg, ConfigValue: types.StringValue(values[attrName].(string)),
			}, resp)
			if resp.Diagnostics.HasError() {
				return true
			}
		}
		return false
	}
	feed := map[string]any{"feed_id": feedPackageTestFeedID}
	merge := func(extra map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range feed {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	assert.True(t, failed("package_name", merge(map[string]any{"package_name": "x"})), "package_name without protocol_type")
	assert.False(t, failed("package_name", merge(map[string]any{"package_name": "x", "protocol_type": "npm"})))
	assert.True(t, failed("protocol_type", merge(map[string]any{"package_id": feedPackageTestPackageID, "protocol_type": "npm"})), "protocol_type with package_id")
	assert.False(t, failed("protocol_type", merge(map[string]any{"package_name": "x", "protocol_type": "npm"})))
	assert.True(t, failed("package_id", merge(map[string]any{"package_id": "nope"})), "package_id must be a UUID")
	assert.False(t, failed("package_id", merge(map[string]any{"package_id": feedPackageTestPackageID})))
}
