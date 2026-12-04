//go:build all || feed

package feed

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	feedPackageTestPackageID = "33333333-3333-3333-3333-333333333333"
	feedPackageTestVersionID = "44444444-4444-4444-4444-444444444444"
	feedPackageTestOtherID   = "55555555-5555-5555-5555-555555555555"
)

// feedPackageDSRun runs the data source's Read over a config built from cfg
// (strings and bools; every other attribute is null) and returns the response.
func feedPackageDSRun(t *testing.T, d datasource.DataSource, mock *azdosdkmocks.MockFeedClient, cfg map[string]any) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	if c, ok := d.(datasource.DataSourceWithConfigure); ok {
		var resp datasource.ConfigureResponse
		c.Configure(ctx, datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{FeedClient: mock, Ctx: ctx}}, &resp)
		require.False(t, resp.Diagnostics.HasError())
	}
	var sch datasource.SchemaResponse
	d.Schema(ctx, datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)
	require.False(t, sch.Schema.ValidateImplementation(ctx).HasError())

	typ := sch.Schema.Type().TerraformType(ctx).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.AttributeTypes {
		switch v := cfg[name].(type) {
		case string:
			vals[name] = tftypes.NewValue(at, v)
		case bool:
			vals[name] = tftypes.NewValue(at, v)
		default:
			vals[name] = tftypes.NewValue(at, nil)
		}
	}
	raw := tftypes.NewValue(typ, vals)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(typ, nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: raw}}, resp)
	return resp
}

func feedPackageDSString(t *testing.T, resp *datasource.ReadResponse, p string) string {
	t.Helper()
	var v types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root(p), &v).HasError(), p)
	return v.ValueString()
}

func feedPackageDSAttr(t *testing.T, resp *datasource.ReadResponse, p path.Path, target any) {
	t.Helper()
	require.False(t, resp.State.GetAttribute(context.Background(), p, target).HasError(), p.String())
}

func feedPackageTestMock(t *testing.T) *azdosdkmocks.MockFeedClient {
	t.Helper()
	return azdosdkmocks.NewMockFeedClient(gomock.NewController(t))
}

func feedPackageTestUUID(s string) *uuid.UUID {
	u := uuid.MustParse(s)
	return &u
}

func feedPackageTestTime(s string) *azuredevops.Time {
	ts, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &azuredevops.Time{Time: ts}
}

func feedPackageTestViews() *[]feedapi.FeedView {
	typ, vis := feedapi.FeedViewType("release"), feedapi.FeedVisibility("private")
	return &[]feedapi.FeedView{{Id: feedPackageTestUUID(feedPackageTestOtherID), Name: converter.String("Release"), Type: &typ, Visibility: &vis}}
}

func feedPackageTestMinimal(id, version string, latest bool) feedapi.MinimalPackageVersion {
	return feedapi.MinimalPackageVersion{
		Id: feedPackageTestUUID(id), Version: &version, NormalizedVersion: &version, IsLatest: &latest,
		PublishDate: feedPackageTestTime("2026-12-04T09:00:00Z"), Views: feedPackageTestViews(),
	}
}

// ── betterado_feed_packages ───────────────────────────────────────────────────

func TestUnitFeedPackagesDataSource_Read_mapsPackagesAndPassesFilters(t *testing.T) {
	mock := feedPackageTestMock(t)
	var got feedapi.GetPackagesArgs
	mock.EXPECT().GetPackages(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a feedapi.GetPackagesArgs) (*[]feedapi.Package, error) {
		got = a
		return &[]feedapi.Package{{
			Id: feedPackageTestUUID(feedPackageTestPackageID), Name: converter.String("left-pad"), NormalizedName: converter.String("left-pad"),
			ProtocolType: converter.String("Npm"),
			Versions:     &[]feedapi.MinimalPackageVersion{feedPackageTestMinimal(feedPackageTestVersionID, "1.0.0", true)},
		}}, nil
	})

	resp := feedPackageDSRun(t, NewFeedPackagesDataSource(), mock, map[string]any{
		"feed_id": feedPackageTestFeedID, "project_id": feedPackageTestProjectID, "protocol_type": "npm",
		"package_name_query": "left", "include_all_versions": true, "include_deleted": false, "is_listed": false,
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, feedPackageTestFeedID, *got.FeedId)
	assert.Equal(t, feedPackageTestProjectID, *got.Project)
	assert.Equal(t, "npm", *got.ProtocolType)
	assert.Equal(t, "left", *got.PackageNameQuery)
	assert.True(t, *got.IncludeAllVersions)
	assert.False(t, *got.IncludeDeleted, "an explicit false is sent, not dropped")
	assert.False(t, *got.IsListed)
	assert.Nil(t, got.IncludeDescription, "an unset filter is not sent")
	assert.Nil(t, got.DirectUpstreamId)

	assert.Equal(t, feedPackageTestProjectID+"/"+feedPackageTestFeedID+"/packages/npm/left", feedPackageDSString(t, resp, "id"))
	var list types.List
	feedPackageDSAttr(t, resp, path.Root("packages"), &list)
	require.Len(t, list.Elements(), 1)
	pkg := list.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue(feedPackageTestPackageID), pkg["id"])
	assert.Equal(t, types.StringValue("Npm"), pkg["protocol_type"])
	assert.Equal(t, types.BoolValue(false), pkg["is_cached"])
	versions := pkg["versions"].(types.List).Elements()
	require.Len(t, versions, 1)
	v := versions[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("1.0.0"), v["version"])
	assert.Equal(t, types.BoolValue(true), v["is_latest"])
	assert.Equal(t, types.BoolValue(false), v["is_deleted"], "an absent flag is false")
	assert.True(t, v["is_listed"].IsNull(), "an absent listed flag stays unspecified")
	assert.Equal(t, types.StringValue("2026-12-04T09:00:00Z"), v["publish_date"])
	views := v["views"].(types.List).Elements()
	require.Len(t, views, 1)
	assert.Equal(t, types.StringValue("Release"), views[0].(types.Object).Attributes()["name"])
}

func TestUnitFeedPackagesDataSource_Read_directUpstreamAndEmpty(t *testing.T) {
	mock := feedPackageTestMock(t)
	var got feedapi.GetPackagesArgs
	mock.EXPECT().GetPackages(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a feedapi.GetPackagesArgs) (*[]feedapi.Package, error) {
		got = a
		return &[]feedapi.Package{}, nil
	})
	resp := feedPackageDSRun(t, NewFeedPackagesDataSource(), mock, map[string]any{
		"feed_id": "my-feed", "direct_upstream_id": feedPackageTestOtherID,
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, feedPackageTestOtherID, got.DirectUpstreamId.String())
	assert.Nil(t, got.Project)
	var list types.List
	feedPackageDSAttr(t, resp, path.Root("packages"), &list)
	assert.False(t, list.IsNull())
	assert.Empty(t, list.Elements())
	assert.Equal(t, "my-feed/packages", feedPackageDSString(t, resp, "id"))
}

func TestUnitFeedPackagesDataSource_Read_pages(t *testing.T) {
	mock := feedPackageTestMock(t)
	page := func(from, n int) *[]feedapi.Package {
		out := make([]feedapi.Package, 0, n)
		for i := from; i < from+n; i++ {
			id := uuid.New()
			out = append(out, feedapi.Package{Id: &id, Name: converter.String("p" + string(rune('a'+i%26)))})
		}
		return &out
	}
	first := page(0, feedPackagesPageSize)
	skips := []int{}
	mock.EXPECT().GetPackages(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a feedapi.GetPackagesArgs) (*[]feedapi.Package, error) {
		skips = append(skips, *a.Skip)
		assert.Equal(t, feedPackagesPageSize, *a.Top)
		if *a.Skip == 0 {
			return first, nil
		}
		return page(feedPackagesPageSize, 7), nil
	}).Times(2)

	resp := feedPackageDSRun(t, NewFeedPackagesDataSource(), mock, map[string]any{"feed_id": feedPackageTestFeedID})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []int{0, feedPackagesPageSize}, skips)
	var list types.List
	feedPackageDSAttr(t, resp, path.Root("packages"), &list)
	assert.Len(t, list.Elements(), feedPackagesPageSize+7)
}

func TestUnitFeedPackagesDataSource_Read_stopsWhenAPageRepeats(t *testing.T) {
	mock := feedPackageTestMock(t)
	full := make([]feedapi.Package, 0, feedPackagesPageSize)
	for i := 0; i < feedPackagesPageSize; i++ {
		id := uuid.New()
		full = append(full, feedapi.Package{Id: &id})
	}
	// A service that ignores $skip returns the same full page every time.
	mock.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(&full, nil).Times(2)

	resp := feedPackageDSRun(t, NewFeedPackagesDataSource(), mock, map[string]any{"feed_id": feedPackageTestFeedID})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var list types.List
	feedPackageDSAttr(t, resp, path.Root("packages"), &list)
	assert.Len(t, list.Elements(), feedPackagesPageSize, "the repeated page adds nothing")
}

func TestUnitFeedPackagesDataSource_Read_errors(t *testing.T) {
	mock := feedPackageTestMock(t)
	mock.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound), Message: converter.String("no feed")})
	resp := feedPackageDSRun(t, NewFeedPackagesDataSource(), mock, map[string]any{"feed_id": feedPackageTestFeedID})
	require.True(t, resp.Diagnostics.HasError(), "a missing feed is an error for a data source")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), feedPackageTestFeedID)
}

// ── betterado_feed_package_versions ───────────────────────────────────────────

func feedPackageTestFullVersion() feedapi.PackageVersion {
	files := []feedapi.PackageFile{
		{Name: converter.String("package.json")},
		{Name: converter.String("lib"), Children: &[]feedapi.PackageFile{{Name: converter.String("index.js")}}},
	}
	srcType := feedapi.UpstreamSourceType("public")
	return feedapi.PackageVersion{
		Id: feedPackageTestUUID(feedPackageTestVersionID), Version: converter.String("1.0.0"), NormalizedVersion: converter.String("1.0.0"),
		IsLatest: converter.Bool(true), IsListed: converter.Bool(true), PublishDate: feedPackageTestTime("2026-12-04T09:00:00Z"),
		DeletedDate: feedPackageTestTime("2026-12-05T10:00:00Z"),
		Author:      converter.String("ada"), Description: converter.String("desc"), Summary: converter.String("sum"),
		Tags:         &[]string{"a", "b"},
		Dependencies: &[]feedapi.PackageDependency{{Group: converter.String("net8"), PackageName: converter.String("dep"), VersionRange: converter.String("[1,2)")}},
		Files:        &files,
		SourceChain:  &[]feedapi.UpstreamSource{{Id: feedPackageTestUUID(feedPackageTestOtherID), Name: converter.String("npmjs"), Location: converter.String("https://registry.npmjs.org/"), Protocol: converter.String("npm"), UpstreamSourceType: &srcType}},
		OtherVersions: &[]feedapi.MinimalPackageVersion{
			feedPackageTestMinimal(feedPackageTestVersionID, "1.0.0", true), feedPackageTestMinimal(feedPackageTestOtherID, "0.9.0", false),
		},
		ProtocolMetadata: &feedapi.ProtocolMetadata{SchemaVersion: converter.Int(1), Data: map[string]any{"license": "MIT"}},
		Views:            feedPackageTestViews(),
	}
}

func TestUnitFeedPackageVersionsDataSource_Read(t *testing.T) {
	mock := feedPackageTestMock(t)
	var got feedapi.GetPackageVersionsArgs
	mock.EXPECT().GetPackageVersions(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a feedapi.GetPackageVersionsArgs) (*[]feedapi.PackageVersion, error) {
		got = a
		return &[]feedapi.PackageVersion{feedPackageTestFullVersion()}, nil
	})

	resp := feedPackageDSRun(t, NewFeedPackageVersionsDataSource(), mock, map[string]any{
		"feed_id": feedPackageTestFeedID, "package_id": feedPackageTestPackageID, "is_deleted": false,
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, feedPackageTestPackageID, *got.PackageId)
	assert.False(t, *got.IsDeleted)
	assert.Nil(t, got.IsListed)
	assert.Equal(t, feedPackageTestFeedID+"/"+feedPackageTestPackageID+"/versions", feedPackageDSString(t, resp, "id"))

	var list types.List
	feedPackageDSAttr(t, resp, path.Root("versions"), &list)
	require.Len(t, list.Elements(), 1)
	v := list.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("ada"), v["author"])
	assert.Equal(t, types.StringValue("2026-12-05T10:00:00Z"), v["deleted_date"])
	assert.Equal(t, types.Int64Value(1), v["protocol_metadata_schema_version"])
	var meta map[string]string
	require.NoError(t, json.Unmarshal([]byte(v["protocol_metadata_json"].(types.String).ValueString()), &meta))
	assert.Equal(t, "MIT", meta["license"])
	assert.Equal(t, []string{"package.json", "lib/index.js"}, feedPackageTestStrings(t, v["file_names"]))
	assert.Equal(t, []string{"a", "b"}, feedPackageTestStrings(t, v["tags"]))
	deps := v["dependencies"].(types.List).Elements()
	require.Len(t, deps, 1)
	assert.Equal(t, types.StringValue("[1,2)"), deps[0].(types.Object).Attributes()["version_range"])
	chain := v["source_chain"].(types.List).Elements()
	require.Len(t, chain, 1)
	assert.Equal(t, types.StringValue("public"), chain[0].(types.Object).Attributes()["upstream_source_type"])
	assert.Len(t, v["other_versions"].(types.List).Elements(), 2)
}

func feedPackageTestStrings(t *testing.T, v any) []string {
	t.Helper()
	list, ok := v.(types.List)
	require.True(t, ok)
	out := []string{}
	for _, e := range list.Elements() {
		out = append(out, e.(types.String).ValueString())
	}
	return out
}

func TestUnitFeedPackageVersionsDataSource_Read_sparseVersionHasNullCollections(t *testing.T) {
	mock := feedPackageTestMock(t)
	mock.EXPECT().GetPackageVersions(gomock.Any(), gomock.Any()).Return(&[]feedapi.PackageVersion{{Id: feedPackageTestUUID(feedPackageTestVersionID)}}, nil)
	resp := feedPackageDSRun(t, NewFeedPackageVersionsDataSource(), mock, map[string]any{"feed_id": feedPackageTestFeedID, "package_id": feedPackageTestPackageID})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var list types.List
	feedPackageDSAttr(t, resp, path.Root("versions"), &list)
	v := list.Elements()[0].(types.Object).Attributes()
	assert.True(t, v["tags"].IsNull())
	assert.True(t, v["dependencies"].IsNull())
	assert.True(t, v["protocol_metadata_json"].IsNull())
	assert.True(t, v["author"].IsNull())
}

func TestUnitFeedPackageVersionsDataSource_Read_error(t *testing.T) {
	mock := feedPackageTestMock(t)
	mock.EXPECT().GetPackageVersions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := feedPackageDSRun(t, NewFeedPackageVersionsDataSource(), mock, map[string]any{"feed_id": feedPackageTestFeedID, "package_id": feedPackageTestPackageID})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

// ── betterado_feed_package_version ────────────────────────────────────────────

func TestUnitFeedPackageVersionDataSource_Read_byID(t *testing.T) {
	mock := feedPackageTestMock(t)
	mock.EXPECT().GetPackageVersion(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a feedapi.GetPackageVersionArgs) (*feedapi.PackageVersion, error) {
		assert.Equal(t, feedPackageTestVersionID, *a.PackageVersionId)
		assert.Equal(t, feedPackageTestPackageID, *a.PackageId)
		assert.Equal(t, feedPackageTestProjectID, *a.Project)
		v := feedPackageTestFullVersion()
		return &v, nil
	})

	resp := feedPackageDSRun(t, NewFeedPackageVersionDataSource(), mock, map[string]any{
		"feed_id": feedPackageTestFeedID, "project_id": feedPackageTestProjectID, "package_id": feedPackageTestPackageID,
		"package_version_id": feedPackageTestVersionID,
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "1.0.0", feedPackageDSString(t, resp, "version"))
	assert.Equal(t, feedPackageTestVersionID, feedPackageDSString(t, resp, "id"))
	assert.Equal(t, feedPackageTestVersionID, feedPackageDSString(t, resp, "package_version_id"))
	assert.Equal(t, feedPackageTestFeedID, feedPackageDSString(t, resp, "feed_id"), "config attributes are kept")
	assert.Equal(t, feedPackageTestProjectID, feedPackageDSString(t, resp, "project_id"))
	assert.Equal(t, "ada", feedPackageDSString(t, resp, "author"))
	var isLatest types.Bool
	feedPackageDSAttr(t, resp, path.Root("is_latest"), &isLatest)
	assert.True(t, isLatest.ValueBool())
	var others types.List
	feedPackageDSAttr(t, resp, path.Root("other_versions"), &others)
	assert.Len(t, others.Elements(), 2)
}

func TestUnitFeedPackageVersionDataSource_Read_byVersionMatchesNormalizedForm(t *testing.T) {
	mock := feedPackageTestMock(t)
	other := feedPackageTestMinimal(feedPackageTestOtherID, "0.9.0", false)
	listed := []feedapi.PackageVersion{
		{Id: other.Id, Version: other.Version, NormalizedVersion: other.NormalizedVersion},
		{Id: feedPackageTestUUID(feedPackageTestVersionID), Version: converter.String("1.0.0-Beta.1"), NormalizedVersion: converter.String("1.0.0-beta.1")},
		{Version: converter.String("no-id")},
	}
	mock.EXPECT().GetPackageVersions(gomock.Any(), gomock.Any()).Return(&listed, nil)
	mock.EXPECT().GetPackageVersion(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a feedapi.GetPackageVersionArgs) (*feedapi.PackageVersion, error) {
		assert.Equal(t, feedPackageTestVersionID, *a.PackageVersionId)
		return &feedapi.PackageVersion{Id: feedPackageTestUUID(feedPackageTestVersionID), Version: converter.String("1.0.0-Beta.1")}, nil
	})

	resp := feedPackageDSRun(t, NewFeedPackageVersionDataSource(), mock, map[string]any{
		"feed_id": feedPackageTestFeedID, "package_id": feedPackageTestPackageID, "version": "1.0.0-beta.1",
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, feedPackageTestVersionID, feedPackageDSString(t, resp, "package_version_id"))
	assert.Equal(t, "1.0.0-Beta.1", feedPackageDSString(t, resp, "version"))
}

func TestUnitFeedPackageVersionDataSource_Read_errors(t *testing.T) {
	cfg := map[string]any{"feed_id": feedPackageTestFeedID, "package_id": feedPackageTestPackageID, "version": "9.9.9"}

	mock := feedPackageTestMock(t)
	mock.EXPECT().GetPackageVersions(gomock.Any(), gomock.Any()).Return(&[]feedapi.PackageVersion{}, nil)
	resp := feedPackageDSRun(t, NewFeedPackageVersionDataSource(), mock, cfg)
	require.True(t, resp.Diagnostics.HasError(), "an unknown version is an error")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "9.9.9")

	mock = feedPackageTestMock(t)
	mock.EXPECT().GetPackageVersions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	assert.True(t, feedPackageDSRun(t, NewFeedPackageVersionDataSource(), mock, cfg).Diagnostics.HasError())

	byID := map[string]any{"feed_id": feedPackageTestFeedID, "package_id": feedPackageTestPackageID, "package_version_id": feedPackageTestVersionID}
	mock = feedPackageTestMock(t)
	mock.EXPECT().GetPackageVersion(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound), Message: converter.String("gone")})
	resp = feedPackageDSRun(t, NewFeedPackageVersionDataSource(), mock, byID)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Package version not found", resp.Diagnostics.Errors()[0].Summary())

	mock = feedPackageTestMock(t)
	mock.EXPECT().GetPackageVersion(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	assert.True(t, feedPackageDSRun(t, NewFeedPackageVersionDataSource(), mock, byID).Diagnostics.HasError())
}

func TestUnitFeedPackageVersionDataSource_ConfigValidators_exactlyOneOf(t *testing.T) {
	d := NewFeedPackageVersionDataSource().(*feedPackageVersionDataSource)
	var sch datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	typ := sch.Schema.Type().TerraformType(context.Background()).(tftypes.Object)

	validate := func(cfg map[string]string) bool {
		vals := map[string]tftypes.Value{}
		for name, at := range typ.AttributeTypes {
			if v, ok := cfg[name]; ok {
				vals[name] = tftypes.NewValue(at, v)
			} else {
				vals[name] = tftypes.NewValue(at, nil)
			}
		}
		config := tfsdk.Config{Schema: sch.Schema, Raw: tftypes.NewValue(typ, vals)}
		for _, v := range d.ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: config}, resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	base := map[string]string{"feed_id": feedPackageTestFeedID, "package_id": feedPackageTestPackageID}
	with := func(k, v string) map[string]string {
		m := map[string]string{}
		for a, b := range base {
			m[a] = b
		}
		m[k] = v
		return m
	}
	assert.True(t, validate(with("version", "1.0.0")))
	assert.True(t, validate(with("package_version_id", feedPackageTestVersionID)))
	assert.False(t, validate(base), "neither set")
	both := with("version", "1.0.0")
	both["package_version_id"] = feedPackageTestVersionID
	assert.False(t, validate(both), "both set")
}

// ── betterado_feed_package_version_provenance ─────────────────────────────────

func TestUnitFeedPackageVersionProvenanceDataSource_Read(t *testing.T) {
	mock := feedPackageTestMock(t)
	mock.EXPECT().GetPackageVersionProvenance(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a feedapi.GetPackageVersionProvenanceArgs) (*feedapi.PackageVersionProvenance, error) {
		assert.Equal(t, feedPackageTestPackageID, a.PackageId.String())
		assert.Equal(t, feedPackageTestVersionID, a.PackageVersionId.String())
		assert.Equal(t, feedPackageTestProjectID, *a.Project)
		return &feedapi.PackageVersionProvenance{Provenance: &feedapi.Provenance{
			ProvenanceSource:      converter.String("InternalBuild"),
			PublisherUserIdentity: feedPackageTestUUID(feedPackageTestOtherID),
			UserAgent:             converter.String("npm/10"),
			Data:                  &map[string]string{"Build.BuildId": "42"},
		}}, nil
	})

	resp := feedPackageDSRun(t, NewFeedPackageVersionProvenanceDataSource(), mock, map[string]any{
		"feed_id": feedPackageTestFeedID, "project_id": feedPackageTestProjectID,
		"package_id": feedPackageTestPackageID, "package_version_id": feedPackageTestVersionID,
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "InternalBuild", feedPackageDSString(t, resp, "provenance_source"))
	assert.Equal(t, feedPackageTestOtherID, feedPackageDSString(t, resp, "publisher_user_identity_id"))
	assert.Equal(t, "npm/10", feedPackageDSString(t, resp, "user_agent"))
	var data map[string]string
	feedPackageDSAttr(t, resp, path.Root("data"), &data)
	assert.Equal(t, map[string]string{"Build.BuildId": "42"}, data)
	assert.Equal(t, feedPackageTestProjectID+"/"+feedPackageTestFeedID+"/"+feedPackageTestPackageID+"/"+feedPackageTestVersionID+"/provenance", feedPackageDSString(t, resp, "id"))
}

func TestUnitFeedPackageVersionProvenanceDataSource_Read_noProvenanceIsNull(t *testing.T) {
	mock := feedPackageTestMock(t)
	mock.EXPECT().GetPackageVersionProvenance(gomock.Any(), gomock.Any()).Return(&feedapi.PackageVersionProvenance{}, nil)
	resp := feedPackageDSRun(t, NewFeedPackageVersionProvenanceDataSource(), mock, map[string]any{
		"feed_id": feedPackageTestFeedID, "package_id": feedPackageTestPackageID, "package_version_id": feedPackageTestVersionID,
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var data types.Map
	feedPackageDSAttr(t, resp, path.Root("data"), &data)
	assert.True(t, data.IsNull())
	assert.Empty(t, feedPackageDSString(t, resp, "provenance_source"))
}

func TestUnitFeedPackageVersionProvenanceDataSource_Read_errors(t *testing.T) {
	cfg := map[string]any{"feed_id": feedPackageTestFeedID, "package_id": feedPackageTestPackageID, "package_version_id": feedPackageTestVersionID}

	mock := feedPackageTestMock(t)
	mock.EXPECT().GetPackageVersionProvenance(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound), Message: converter.String("gone")})
	resp := feedPackageDSRun(t, NewFeedPackageVersionProvenanceDataSource(), mock, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Package version not found", resp.Diagnostics.Errors()[0].Summary())

	mock = feedPackageTestMock(t)
	mock.EXPECT().GetPackageVersionProvenance(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp = feedPackageDSRun(t, NewFeedPackageVersionProvenanceDataSource(), mock, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

// ── shared ────────────────────────────────────────────────────────────────────

func TestUnitFeedPackageFileNames_flattensTheTree(t *testing.T) {
	files := []feedapi.PackageFile{
		{Name: converter.String("a.txt")},
		{Name: converter.String("dir/"), Children: &[]feedapi.PackageFile{{Name: converter.String("b.txt")}, {Name: converter.String("sub"), Children: &[]feedapi.PackageFile{{Name: converter.String("c.txt")}}}}},
		{},
	}
	assert.Equal(t, []string{"a.txt", "dir/b.txt", "dir/sub/c.txt"}, feedPackageFileNames(files, ""))
}
