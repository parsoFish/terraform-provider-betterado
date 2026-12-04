//go:build all || feed

package feed

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/universal"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/upackpackaging"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// feedUniversalFake is a universalpackages.Client that records its arguments
// and returns what the test sets.
type feedUniversalFake struct {
	metaArgs upackpackaging.GetPackageMetadataArgs
	meta     *upackpackaging.UPackPackageMetadata
	metaErr  error

	versionArgs universal.GetPackageVersionArgs
	version     *universal.Package
	versionErr  error
}

func (f *feedUniversalFake) GetPackageMetadata(_ context.Context, args upackpackaging.GetPackageMetadataArgs) (*upackpackaging.UPackPackageMetadata, error) {
	f.metaArgs = args
	return f.meta, f.metaErr
}

func (f *feedUniversalFake) GetPackageVersion(_ context.Context, args universal.GetPackageVersionArgs) (*universal.Package, error) {
	f.versionArgs = args
	return f.version, f.versionErr
}

func feedUniversalTestClient(f *feedUniversalFake) *client.AggregatedClient {
	return &client.AggregatedClient{UniversalPackagesClient: f, Ctx: context.Background()}
}

func feedUniversalMetadataTestConfig() feedUniversalPackageMetadataDataSourceModel {
	return feedUniversalPackageMetadataDataSourceModel{
		ID: types.StringNull(), FeedID: types.StringValue("my-feed"), ProjectID: types.StringNull(),
		PackageName: types.StringValue("tool"), PackageVersion: types.StringValue("1.2.3"),
		Description: types.StringNull(), ManifestID: types.StringNull(), PackageSize: types.Int64Null(),
		SuperRootID: types.StringNull(), Version: types.StringNull(),
	}
}

func TestFeedUniversalPackageMetadataDataSource_Read(t *testing.T) {
	size := uint64(5 << 30) // larger than an int32
	fake := &feedUniversalFake{meta: &upackpackaging.UPackPackageMetadata{
		Description: converter.String("a tool"), ManifestId: converter.String("manifest-1"),
		PackageSize: &size, SuperRootId: converter.String("root-1"), Version: converter.String("1.2.3"),
	}}
	d := &feedUniversalPackageMetadataDataSource{client: feedUniversalTestClient(fake)}

	cfg := feedUniversalMetadataTestConfig()
	cfg.ProjectID = types.StringValue("11111111-1111-1111-1111-111111111111")
	resp := feedListDSRead(t, d, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedUniversalPackageMetadataDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())

	assert.Equal(t, "my-feed", *fake.metaArgs.FeedId)
	assert.Equal(t, "tool", *fake.metaArgs.PackageName)
	assert.Equal(t, "1.2.3", *fake.metaArgs.PackageVersion)
	assert.Equal(t, "11111111-1111-1111-1111-111111111111", *fake.metaArgs.Project)
	assert.Equal(t, "my-feed/tool/1.2.3", got.ID.ValueString())
	assert.Equal(t, "a tool", got.Description.ValueString())
	assert.Equal(t, "manifest-1", got.ManifestID.ValueString())
	assert.Equal(t, int64(5<<30), got.PackageSize.ValueInt64())
	assert.Equal(t, "root-1", got.SuperRootID.ValueString())
	assert.Equal(t, "1.2.3", got.Version.ValueString())
}

func TestFeedUniversalPackageMetadataDataSource_Read_SparseResponse(t *testing.T) {
	fake := &feedUniversalFake{meta: &upackpackaging.UPackPackageMetadata{ManifestId: converter.String("m")}}
	d := &feedUniversalPackageMetadataDataSource{client: feedUniversalTestClient(fake)}
	resp := feedListDSRead(t, d, feedUniversalMetadataTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedUniversalPackageMetadataDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Nil(t, fake.metaArgs.Project, "no project asks for an organisation feed")
	assert.Equal(t, "", got.Description.ValueString())
	assert.Equal(t, int64(0), got.PackageSize.ValueInt64())
	assert.False(t, got.PackageSize.IsNull(), "every computed attribute is set")
}

func TestFeedUniversalPackageMetadataDataSource_Read_SizeBeyondInt64(t *testing.T) {
	size := uint64(math.MaxInt64) + 1
	fake := &feedUniversalFake{meta: &upackpackaging.UPackPackageMetadata{PackageSize: &size}}
	d := &feedUniversalPackageMetadataDataSource{client: feedUniversalTestClient(fake)}
	resp := feedListDSRead(t, d, feedUniversalMetadataTestConfig())
	require.True(t, resp.Diagnostics.HasError())
}

func TestFeedUniversalPackageMetadataDataSource_Read_Errors(t *testing.T) {
	cases := map[string]struct {
		fake *feedUniversalFake
		want string
	}{
		"not found": {&feedUniversalFake{metaErr: feedListDSNotFound()}, "no Universal Package"},
		"failure":   {&feedUniversalFake{metaErr: errors.New("boom")}, "boom"},
		"empty":     {&feedUniversalFake{}, "no metadata"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			d := &feedUniversalPackageMetadataDataSource{client: feedUniversalTestClient(tc.fake)}
			resp := feedListDSRead(t, d, feedUniversalMetadataTestConfig())
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.want)
		})
	}
}

func feedUniversalVersionTestConfig() feedUniversalPackageVersionDataSourceModel {
	return feedUniversalPackageVersionDataSourceModel{
		ID: types.StringNull(), FeedID: types.StringValue("my-feed"), ProjectID: types.StringNull(),
		PackageName: types.StringValue("tool"), PackageVersion: types.StringValue("1.2.3"), ShowDeleted: types.BoolNull(),
		PackageID: types.StringNull(), Name: types.StringNull(), Version: types.StringNull(),
		DeletedDate: types.StringNull(), PermanentlyDeletedDate: types.StringNull(),
	}
}

func TestFeedUniversalPackageVersionDataSource_Read(t *testing.T) {
	deleted := time.Date(2026, 12, 4, 8, 19, 37, 0, time.UTC)
	purged := deleted.AddDate(0, 0, 30)
	fake := &feedUniversalFake{version: &universal.Package{
		Id: converter.String("pkg-1"), Name: converter.String("tool"), Version: converter.String("1.2.3"),
		DeletedDate:            &azuredevops.Time{Time: deleted},
		PermanentlyDeletedDate: &azuredevops.Time{Time: purged},
	}}
	d := &feedUniversalPackageVersionDataSource{client: feedUniversalTestClient(fake)}

	cfg := feedUniversalVersionTestConfig()
	cfg.ShowDeleted = types.BoolValue(true)
	resp := feedListDSRead(t, d, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedUniversalPackageVersionDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())

	require.NotNil(t, fake.versionArgs.ShowDeleted)
	assert.True(t, *fake.versionArgs.ShowDeleted)
	assert.Equal(t, "my-feed/tool/1.2.3", got.ID.ValueString())
	assert.Equal(t, "pkg-1", got.PackageID.ValueString())
	assert.Equal(t, "tool", got.Name.ValueString())
	assert.Equal(t, "1.2.3", got.Version.ValueString())
	assert.Equal(t, "2026-12-04T08:19:37Z", got.DeletedDate.ValueString())
	assert.Equal(t, "2027-01-03T08:19:37Z", got.PermanentlyDeletedDate.ValueString())
}

func TestFeedUniversalPackageVersionDataSource_Read_NotDeleted(t *testing.T) {
	fake := &feedUniversalFake{version: &universal.Package{Id: converter.String("pkg-1"), Name: converter.String("tool"), Version: converter.String("1.2.3")}}
	d := &feedUniversalPackageVersionDataSource{client: feedUniversalTestClient(fake)}
	resp := feedListDSRead(t, d, feedUniversalVersionTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedUniversalPackageVersionDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Nil(t, fake.versionArgs.ShowDeleted, "an unset flag is not sent")
	assert.Equal(t, "", got.DeletedDate.ValueString(), "a version that was not deleted has no date")
	assert.False(t, got.DeletedDate.IsNull())
	assert.Equal(t, "", got.PermanentlyDeletedDate.ValueString())
}

func TestFeedUniversalPackageVersionDataSource_Read_Errors(t *testing.T) {
	cases := map[string]struct {
		fake *feedUniversalFake
		want string
	}{
		"not found": {&feedUniversalFake{versionErr: feedListDSNotFound()}, "no Universal Package"},
		"failure":   {&feedUniversalFake{versionErr: errors.New("boom")}, "boom"},
		"empty":     {&feedUniversalFake{}, "returned nothing"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			d := &feedUniversalPackageVersionDataSource{client: feedUniversalTestClient(tc.fake)}
			resp := feedListDSRead(t, d, feedUniversalVersionTestConfig())
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.want)
		})
	}
}
