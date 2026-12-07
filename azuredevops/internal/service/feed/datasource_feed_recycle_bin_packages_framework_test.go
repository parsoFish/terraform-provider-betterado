//go:build all || feed

package feed

import (
	"context"
	"errors"
	"fmt"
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

var (
	feedRecycleBinTestPackageID = uuid.MustParse("66666666-6666-6666-6666-666666666666")
	feedRecycleBinTestVersionID = uuid.MustParse("77777777-7777-7777-7777-777777777777")
)

func feedRecycleBinTestSource(t *testing.T) (*feedRecycleBinPackagesDataSource, *azdosdkmocks.MockFeedClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockFeedClient(gomock.NewController(t))
	return &feedRecycleBinPackagesDataSource{client: &client.AggregatedClient{FeedClient: mock, Ctx: context.Background()}}, mock
}

func feedRecycleBinTestConfig(feed string) feedRecycleBinPackagesDataSourceModel {
	return feedRecycleBinPackagesDataSourceModel{
		ID: types.StringNull(), FeedID: types.StringValue(feed), ProjectID: types.StringNull(),
		ProtocolType: types.StringNull(), PackageNameQuery: types.StringNull(), IncludeAllVersions: types.BoolNull(),
		Packages: types.ListNull(types.ObjectType{AttrTypes: feedRecycleBinPackageAttrTypes}),
	}
}

func TestFeedRecycleBinPackagesDataSource_Read(t *testing.T) {
	d, mock := feedRecycleBinTestSource(t)
	published := time.Date(2026, 12, 4, 8, 19, 37, 0, time.UTC)
	mock.EXPECT().GetRecycleBinPackages(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args feedapi.GetRecycleBinPackagesArgs) (*[]feedapi.Package, error) {
			assert.Equal(t, "my-feed", *args.FeedId)
			assert.Equal(t, "NuGet", *args.ProtocolType)
			assert.Equal(t, "lib", *args.PackageNameQuery)
			assert.True(t, *args.IncludeAllVersions)
			assert.Nil(t, args.Project)
			require.NotNil(t, args.Top)
			require.NotNil(t, args.Skip)
			assert.Equal(t, 0, *args.Skip)
			return &[]feedapi.Package{{
				Id: &feedRecycleBinTestPackageID, Name: converter.String("Lib"), NormalizedName: converter.String("lib"),
				ProtocolType: converter.String("NuGet"),
				Versions: &[]feedapi.MinimalPackageVersion{{
					Id: &feedRecycleBinTestVersionID, Version: converter.String("1.0.0"), NormalizedVersion: converter.String("1.0.0"),
					IsLatest: converter.Bool(true), IsListed: converter.Bool(false),
					PublishDate: &azuredevops.Time{Time: published},
				}, {Version: converter.String("0.9.0")}},
			}}, nil
		},
	)

	cfg := feedRecycleBinTestConfig("my-feed")
	cfg.ProtocolType = types.StringValue("NuGet")
	cfg.PackageNameQuery = types.StringValue("lib")
	cfg.IncludeAllVersions = types.BoolValue(true)
	resp := feedListDSRead(t, d, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedRecycleBinPackagesDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "my-feed", got.ID.ValueString())

	pkgs := got.Packages.Elements()
	require.Len(t, pkgs, 1)
	pkg := pkgs[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue(feedRecycleBinTestPackageID.String()), pkg["id"])
	assert.Equal(t, types.StringValue("Lib"), pkg["name"])
	assert.Equal(t, types.StringValue("lib"), pkg["normalized_name"])
	assert.Equal(t, types.StringValue("NuGet"), pkg["protocol_type"])
	versions := pkg["versions"].(types.List).Elements()
	require.Len(t, versions, 2)
	v1 := versions[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue(feedRecycleBinTestVersionID.String()), v1["id"])
	assert.Equal(t, types.StringValue("1.0.0"), v1["version"])
	assert.Equal(t, types.BoolValue(true), v1["is_latest"])
	assert.Equal(t, types.BoolValue(false), v1["is_listed"])
	assert.Equal(t, types.StringValue("2026-12-04T08:19:37Z"), v1["publish_date"])
	v2 := versions[1].(types.Object).Attributes()
	assert.True(t, v2["is_latest"].IsNull(), "an unreported flag is null, not false")
	assert.Equal(t, types.StringValue(""), v2["publish_date"])
}

func TestFeedRecycleBinPackagesDataSource_Read_EmptyBin(t *testing.T) {
	d, mock := feedRecycleBinTestSource(t)
	mock.EXPECT().GetRecycleBinPackages(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args feedapi.GetRecycleBinPackagesArgs) (*[]feedapi.Package, error) {
			assert.Nil(t, args.ProtocolType)
			assert.Nil(t, args.PackageNameQuery)
			assert.Nil(t, args.IncludeAllVersions, "an unset flag is not sent")
			return &[]feedapi.Package{}, nil
		},
	)
	resp := feedListDSRead(t, d, feedRecycleBinTestConfig("my-feed"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedRecycleBinPackagesDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Packages.IsNull())
	assert.Empty(t, got.Packages.Elements())
}

func feedRecycleBinTestPage(from, n int) *[]feedapi.Package {
	page := make([]feedapi.Package, 0, n)
	for i := from; i < from+n; i++ {
		id := uuid.MustParse(fmt.Sprintf("00000000-0000-0000-0000-%012d", i+1))
		page = append(page, feedapi.Package{Id: &id, Name: converter.String(fmt.Sprintf("p%d", i))})
	}
	return &page
}

func TestFeedRecycleBinPackagesDataSource_Read_Pages(t *testing.T) {
	d, mock := feedRecycleBinTestSource(t)
	gomock.InOrder(
		mock.EXPECT().GetRecycleBinPackages(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args feedapi.GetRecycleBinPackagesArgs) (*[]feedapi.Package, error) {
				assert.Equal(t, 0, *args.Skip)
				return feedRecycleBinTestPage(0, feedRecycleBinPackagesPageSize), nil
			},
		),
		mock.EXPECT().GetRecycleBinPackages(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args feedapi.GetRecycleBinPackagesArgs) (*[]feedapi.Package, error) {
				assert.Equal(t, feedRecycleBinPackagesPageSize, *args.Skip)
				return feedRecycleBinTestPage(feedRecycleBinPackagesPageSize, 3), nil
			},
		),
	)
	resp := feedListDSRead(t, d, feedRecycleBinTestConfig("my-feed"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedRecycleBinPackagesDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Len(t, got.Packages.Elements(), feedRecycleBinPackagesPageSize+3)
}

func TestFeedRecycleBinPackagesDataSource_Read_StopsWhenAPageRepeats(t *testing.T) {
	d, mock := feedRecycleBinTestSource(t)
	// A service that ignores $skip would return the same full page for ever.
	mock.EXPECT().GetRecycleBinPackages(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, feedapi.GetRecycleBinPackagesArgs) (*[]feedapi.Package, error) {
			return feedRecycleBinTestPage(0, feedRecycleBinPackagesPageSize), nil
		},
	).Times(2)
	resp := feedListDSRead(t, d, feedRecycleBinTestConfig("my-feed"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedRecycleBinPackagesDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Len(t, got.Packages.Elements(), feedRecycleBinPackagesPageSize, "the repeated page adds nothing")
}

func TestFeedRecycleBinPackagesDataSource_Read_Errors(t *testing.T) {
	for name, apiErr := range map[string]error{"failure": errors.New("boom"), "feed not found": feedListDSNotFound()} {
		t.Run(name, func(t *testing.T) {
			d, mock := feedRecycleBinTestSource(t)
			mock.EXPECT().GetRecycleBinPackages(gomock.Any(), gomock.Any()).Return(nil, apiErr)
			resp := feedListDSRead(t, d, feedRecycleBinTestConfig("my-feed"))
			require.True(t, resp.Diagnostics.HasError(), "a feed that is not there is an error, not an empty bin")
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "my-feed")
		})
	}
}
