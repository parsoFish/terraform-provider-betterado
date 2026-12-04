//go:build all || feed

package feed

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/maven"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/npm"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/nuget"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/packagingshared"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func feedProtocolAggregated(fake *feedPackageFakeClient) *client.AggregatedClient {
	return &client.AggregatedClient{FeedPackagesClient: fake, Ctx: context.Background()}
}

func feedProtocolSourceChain() *[]packagingshared.UpstreamSourceInfo {
	id := uuid.MustParse("77777777-7777-7777-7777-777777777777")
	public := packagingshared.PackagingSourceTypeValues.Public
	return &[]packagingshared.UpstreamSourceInfo{{
		Id: &id, Name: converter.String("npmjs"), Location: converter.String("https://registry.npmjs.org/"),
		DisplayLocation: converter.String("npmjs.org"), SourceType: &public,
	}}
}

func feedProtocolTime() *azuredevops.Time {
	return &azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
}

func TestUnitFeedNpmPackageVersion_Read_MapsTheNpmState(t *testing.T) {
	fake := &feedPackageFakeClient{npmPkg: &npm.Package{
		Id: converter.String("pkg-id"), DeprecateMessage: converter.String("use v2"),
		UnpublishedDate: feedProtocolTime(), SourceChain: feedProtocolSourceChain(),
	}}
	ds := &feedNpmPackageVersionDataSource{client: feedProtocolAggregated(fake)}
	resp := feedPackageReadDataSource(t, ds, map[string]any{
		"feed_id": feedPackageTestFeedID, "project_id": feedPackageTestProjectID,
		"package_name": "@scope/name", "package_version": "1.2.3",
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.npmArgs, 1)
	assert.Equal(t, "@scope/name", fake.npmArgs[0].PackageName)
	assert.Equal(t, "1.2.3", fake.npmArgs[0].Version)
	assert.Equal(t, feedPackageTestProjectID, fake.npmArgs[0].Project)

	var m feedNpmPackageVersionModel
	require.False(t, resp.State.Get(context.Background(), &m).HasError())
	assert.Equal(t, feedPackageTestProjectID+"/"+feedPackageTestFeedID+"/@scope/name/1.2.3", m.ID.ValueString())
	assert.Equal(t, "pkg-id", m.PackageID.ValueString())
	assert.Equal(t, "use v2", m.DeprecateMessage.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", m.UnpublishedDate.ValueString())
	assert.True(t, m.PermanentlyDeletedDate.IsNull())
	var chain []feedPackageSourceChainModel
	require.False(t, m.SourceChain.ElementsAs(context.Background(), &chain, false).HasError())
	require.Len(t, chain, 1)
	assert.Equal(t, "npmjs", chain[0].Name.ValueString())
	assert.Equal(t, "public", chain[0].SourceType.ValueString())
}

func TestUnitFeedNpmPackageVersion_Read_PublishedDirectlyHasNoChainAndNoDeprecation(t *testing.T) {
	fake := &feedPackageFakeClient{npmPkg: &npm.Package{Id: converter.String("pkg-id")}}
	ds := &feedNpmPackageVersionDataSource{client: feedProtocolAggregated(fake)}
	resp := feedPackageReadDataSource(t, ds, map[string]any{
		"feed_id": feedPackageTestFeedID, "package_name": "left-pad", "package_version": "1.0.0",
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var m feedNpmPackageVersionModel
	require.False(t, resp.State.Get(context.Background(), &m).HasError())
	assert.Equal(t, feedPackageTestFeedID+"/left-pad/1.0.0", m.ID.ValueString())
	assert.True(t, m.DeprecateMessage.IsNull())
	assert.False(t, m.SourceChain.IsNull())
	assert.Empty(t, m.SourceChain.Elements())
}

func TestUnitFeedNugetPackageVersion_Read_MapsTheNugetState(t *testing.T) {
	fake := &feedPackageFakeClient{nugetPkg: &nuget.Package{
		Id: converter.String("nuget-id"), Listed: converter.Bool(false), DeletedDate: feedProtocolTime(),
	}}
	ds := &feedNugetPackageVersionDataSource{client: feedProtocolAggregated(fake)}
	resp := feedPackageReadDataSource(t, ds, map[string]any{
		"feed_id": feedPackageTestFeedID, "package_name": "Acme.Lib", "package_version": "2.0.0", "show_deleted": true,
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.nugetArgs, 1)
	assert.Equal(t, "Acme.Lib", *fake.nugetArgs[0].PackageName)
	assert.Equal(t, "2.0.0", *fake.nugetArgs[0].PackageVersion)
	assert.Nil(t, fake.nugetArgs[0].Project)
	assert.True(t, *fake.nugetArgs[0].ShowDeleted)

	var m feedNugetPackageVersionModel
	require.False(t, resp.State.Get(context.Background(), &m).HasError())
	assert.Equal(t, "nuget-id", m.PackageID.ValueString())
	assert.False(t, m.Listed.IsNull())
	assert.False(t, m.Listed.ValueBool())
	assert.Equal(t, "2026-01-02T03:04:05Z", m.DeletedDate.ValueString())
	assert.True(t, m.PermanentlyDeletedDate.IsNull())
}

func TestUnitFeedNugetPackageVersion_Read_UnspecifiedListedIsNull(t *testing.T) {
	fake := &feedPackageFakeClient{nugetPkg: &nuget.Package{Id: converter.String("nuget-id")}}
	ds := &feedNugetPackageVersionDataSource{client: feedProtocolAggregated(fake)}
	resp := feedPackageReadDataSource(t, ds, map[string]any{
		"feed_id": feedPackageTestFeedID, "package_name": "Acme.Lib", "package_version": "2.0.0",
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var m feedNugetPackageVersionModel
	require.False(t, resp.State.Get(context.Background(), &m).HasError())
	assert.True(t, m.Listed.IsNull())
	assert.Nil(t, fake.nugetArgs[0].ShowDeleted)
}

func TestUnitFeedMavenPackageVersion_Read_MapsTheMavenState(t *testing.T) {
	fake := &feedPackageFakeClient{mavenPkg: &maven.Package{
		Id: converter.String("maven-id"), Name: converter.String("com.acme:lib"), PermanentlyDeletedDate: feedProtocolTime(),
	}}
	ds := &feedMavenPackageVersionDataSource{client: feedProtocolAggregated(fake)}
	resp := feedPackageReadDataSource(t, ds, map[string]any{
		"feed_id": feedPackageTestFeedID, "group_id": "com.acme", "artifact_id": "lib", "package_version": "3.1.0",
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.mavenArgs, 1)
	assert.Equal(t, "com.acme", *fake.mavenArgs[0].GroupId)
	assert.Equal(t, "lib", *fake.mavenArgs[0].ArtifactId)
	assert.Equal(t, "3.1.0", *fake.mavenArgs[0].Version)
	assert.Equal(t, feedPackageTestFeedID, *fake.mavenArgs[0].Feed)

	var m feedMavenPackageVersionModel
	require.False(t, resp.State.Get(context.Background(), &m).HasError())
	assert.Equal(t, feedPackageTestFeedID+"/com.acme/lib/3.1.0", m.ID.ValueString())
	assert.Equal(t, "maven-id", m.PackageID.ValueString())
	assert.Equal(t, "com.acme:lib", m.Name.ValueString())
	assert.True(t, m.DeletedDate.IsNull())
	assert.Equal(t, "2026-01-02T03:04:05Z", m.PermanentlyDeletedDate.ValueString())
}

func TestUnitFeedProtocolPackageVersions_Read_ErrorsAreReportedNotSwallowed(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("no such version")}
	for name, err := range map[string]error{"404": notFound, "transport": errors.New("connection reset")} {
		t.Run("npm "+name, func(t *testing.T) {
			fake := &feedPackageFakeClient{npmErr: err}
			resp := feedPackageReadDataSource(t, &feedNpmPackageVersionDataSource{client: feedProtocolAggregated(fake)}, map[string]any{
				"feed_id": feedPackageTestFeedID, "package_name": "n", "package_version": "1.0.0",
			})
			require.True(t, resp.Diagnostics.HasError())
		})
		t.Run("nuget "+name, func(t *testing.T) {
			fake := &feedPackageFakeClient{nugetErr: err}
			resp := feedPackageReadDataSource(t, &feedNugetPackageVersionDataSource{client: feedProtocolAggregated(fake)}, map[string]any{
				"feed_id": feedPackageTestFeedID, "package_name": "n", "package_version": "1.0.0",
			})
			require.True(t, resp.Diagnostics.HasError())
		})
		t.Run("maven "+name, func(t *testing.T) {
			fake := &feedPackageFakeClient{mavenErr: err}
			resp := feedPackageReadDataSource(t, &feedMavenPackageVersionDataSource{client: feedProtocolAggregated(fake)}, map[string]any{
				"feed_id": feedPackageTestFeedID, "group_id": "g", "artifact_id": "a", "package_version": "1.0.0",
			})
			require.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestUnitFeedProtocolPackageVersions_Read_NilPackageIsAnError(t *testing.T) {
	fake := &feedPackageFakeClient{}
	for name, run := range map[string]func() bool{
		"npm": func() bool {
			return feedPackageReadDataSource(t, &feedNpmPackageVersionDataSource{client: feedProtocolAggregated(fake)}, map[string]any{
				"feed_id": feedPackageTestFeedID, "package_name": "n", "package_version": "1",
			}).Diagnostics.HasError()
		},
		"nuget": func() bool {
			return feedPackageReadDataSource(t, &feedNugetPackageVersionDataSource{client: feedProtocolAggregated(fake)}, map[string]any{
				"feed_id": feedPackageTestFeedID, "package_name": "n", "package_version": "1",
			}).Diagnostics.HasError()
		},
		"maven": func() bool {
			return feedPackageReadDataSource(t, &feedMavenPackageVersionDataSource{client: feedProtocolAggregated(fake)}, map[string]any{
				"feed_id": feedPackageTestFeedID, "group_id": "g", "artifact_id": "a", "package_version": "1",
			}).Diagnostics.HasError()
		},
	} {
		assert.True(t, run(), name)
	}
}
