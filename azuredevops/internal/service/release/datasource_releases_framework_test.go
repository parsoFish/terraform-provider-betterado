//go:build all || release

package release

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

func releasesRead(t *testing.T, mock *azdosdkmocks.MockReleaseClient, cfg releasesDataSourceModel) (*datasource.ReadResponse, releasesDataSourceModel) {
	t.Helper()
	d := &releasesDataSource{client: &client.AggregatedClient{ReleaseClient: mock, Ctx: context.Background()}}
	var sresp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError(), "%v", sresp.Diagnostics)
	s := sresp.Schema

	cfgState := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, cfgState.Set(context.Background(), &cfg).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: cfgState.Raw}}, resp)

	var out releasesDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

// releasesConfig is a configuration with every filter unset.
func releasesConfig() releasesDataSourceModel {
	return releasesDataSourceModel{
		ID:                      types.StringNull(),
		ProjectID:               types.StringValue("proj"),
		DefinitionID:            types.Int64Null(),
		DefinitionEnvironmentID: types.Int64Null(),
		SearchText:              types.StringNull(),
		CreatedBy:               types.StringNull(),
		Status:                  types.StringNull(),
		MinCreatedTime:          types.StringNull(),
		MaxCreatedTime:          types.StringNull(),
		QueryOrder:              types.StringNull(),
		Top:                     types.Int64Null(),
		ArtifactTypeID:          types.StringNull(),
		SourceID:                types.StringNull(),
		ArtifactVersionID:       types.StringNull(),
		SourceBranchFilter:      types.StringNull(),
		IsDeleted:               types.BoolNull(),
		TagFilter:               types.ListNull(types.StringType),
		ReleaseIDFilter:         types.ListNull(types.Int64Type),
		Path:                    types.StringNull(),
	}
}

func releasesSample(id int, name string) releaseapi.Release {
	status := releaseapi.ReleaseStatusValues.Active
	reason := releaseapi.ReleaseReasonValues.Manual
	defID := 4
	created := azuredevops.Time{Time: time.Date(2026, 1, 31, 9, 30, 0, 0, time.UTC)}
	return releaseapi.Release{
		Id:                &id,
		Name:              &name,
		Status:            &status,
		Reason:            &reason,
		Description:       releaseWorkItemsStr("a release"),
		KeepForever:       func() *bool { b := true; return &b }(),
		CreatedOn:         &created,
		CreatedBy:         &webapi.IdentityRef{DisplayName: releaseWorkItemsStr("Ada")},
		ModifiedOn:        &created,
		ModifiedBy:        &webapi.IdentityRef{DisplayName: releaseWorkItemsStr("Grace")},
		ReleaseDefinition: &releaseapi.ReleaseDefinitionShallowReference{Id: &defID, Name: releaseWorkItemsStr("Deploy"), Path: releaseWorkItemsStr(`\ops`)},
		Tags:              &[]string{"gold", "canary"},
	}
}

func TestReleasesDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewReleasesDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_releases", resp.TypeName)
}

func TestReleasesDataSource_Schema(t *testing.T) {
	var resp datasource.SchemaResponse
	NewReleasesDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	attrs := resp.Schema.Attributes
	assert.True(t, attrs["project_id"].IsRequired())
	assert.True(t, attrs["releases"].IsComputed())
	assert.True(t, attrs["id"].IsComputed())
	for _, filter := range []string{
		"definition_id", "definition_environment_id", "search_text", "created_by", "status", "min_created_time",
		"max_created_time", "query_order", "top", "artifact_type_id", "source_id", "artifact_version_id",
		"source_branch_filter", "is_deleted", "tag_filter", "release_id_filter", "path",
	} {
		assert.True(t, attrs[filter].IsOptional(), filter)
		assert.False(t, attrs[filter].IsComputed(), filter)
	}
}

func TestReleasesDataSource_ReadsEveryFieldOfARelease(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockReleaseClient(ctrl)
	mock.EXPECT().GetReleases(gomock.Any(), gomock.Any()).Return(&releaseapi.GetReleasesResponseValue{
		Value: []releaseapi.Release{releasesSample(9, "Release-9"), {}},
	}, nil)

	resp, out := releasesRead(t, mock, releasesConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, out.Releases, 2)
	r := out.Releases[0]
	assert.Equal(t, int64(9), r.ID.ValueInt64())
	assert.Equal(t, "Release-9", r.Name.ValueString())
	assert.Equal(t, "active", r.Status.ValueString())
	assert.Equal(t, "manual", r.Reason.ValueString())
	assert.Equal(t, "a release", r.Description.ValueString())
	assert.True(t, r.KeepForever.ValueBool())
	assert.Equal(t, "2026-01-31T09:30:00Z", r.CreatedOn.ValueString())
	assert.Equal(t, "Ada", r.CreatedBy.ValueString())
	assert.Equal(t, "Grace", r.ModifiedBy.ValueString())
	assert.Equal(t, int64(4), r.ReleaseDefinitionID.ValueInt64())
	assert.Equal(t, "Deploy", r.ReleaseDefinitionName.ValueString())
	assert.Equal(t, `\ops`, r.ReleaseDefinitionPath.ValueString())
	var tags []string
	require.False(t, r.Tags.ElementsAs(context.Background(), &tags, false).HasError())
	assert.Equal(t, []string{"gold", "canary"}, tags)

	empty := out.Releases[1]
	assert.Equal(t, "", empty.Name.ValueString(), "absent fields read as empty, not null")
	assert.False(t, empty.Tags.IsNull())
	assert.True(t, empty.CreatedBy.ValueString() == "" && !empty.CreatedBy.IsNull())
	assert.True(t, out.ID.ValueString() != "")
}

func TestReleasesDataSource_SendsEveryFilter(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockReleaseClient(ctrl)
	var got releaseapi.GetReleasesArgs
	mock.EXPECT().GetReleases(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args releaseapi.GetReleasesArgs) (*releaseapi.GetReleasesResponseValue, error) {
			got = args
			return &releaseapi.GetReleasesResponseValue{}, nil
		},
	)

	cfg := releasesConfig()
	cfg.DefinitionID = types.Int64Value(4)
	cfg.DefinitionEnvironmentID = types.Int64Value(11)
	cfg.SearchText = types.StringValue("Release-")
	cfg.CreatedBy = types.StringValue("ada@example.invalid")
	cfg.Status = types.StringValue("abandoned")
	cfg.MinCreatedTime = types.StringValue("2026-01-01T00:00:00Z")
	cfg.MaxCreatedTime = types.StringValue("2026-02-01T00:00:00Z")
	cfg.QueryOrder = types.StringValue("ascending")
	cfg.ArtifactTypeID = types.StringValue("Build")
	cfg.SourceID = types.StringValue("src")
	cfg.ArtifactVersionID = types.StringValue("77")
	cfg.SourceBranchFilter = types.StringValue("refs/heads/main")
	cfg.IsDeleted = types.BoolValue(true)
	cfg.TagFilter = types.ListValueMust(types.StringType, []attr.Value{types.StringValue("gold")})
	cfg.ReleaseIDFilter = types.ListValueMust(types.Int64Type, []attr.Value{types.Int64Value(3), types.Int64Value(5)})
	cfg.Path = types.StringValue(`\ops`)

	resp, _ := releasesRead(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "proj", *got.Project)
	assert.Equal(t, 4, *got.DefinitionId)
	assert.Equal(t, 11, *got.DefinitionEnvironmentId)
	assert.Equal(t, "Release-", *got.SearchText)
	assert.Equal(t, "ada@example.invalid", *got.CreatedBy)
	assert.Equal(t, releaseapi.ReleaseStatusValues.Abandoned, *got.StatusFilter)
	assert.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), got.MinCreatedTime.Time)
	assert.Equal(t, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), got.MaxCreatedTime.Time)
	assert.Equal(t, releaseapi.ReleaseQueryOrderValues.Ascending, *got.QueryOrder)
	assert.Equal(t, "Build", *got.ArtifactTypeId)
	assert.Equal(t, "src", *got.SourceId)
	assert.Equal(t, "77", *got.ArtifactVersionId)
	assert.Equal(t, "refs/heads/main", *got.SourceBranchFilter)
	assert.True(t, *got.IsDeleted)
	assert.Equal(t, []string{"gold"}, *got.TagFilter)
	assert.Equal(t, []int{3, 5}, *got.ReleaseIdFilter)
	assert.Equal(t, `\ops`, *got.Path)
}

func TestReleasesDataSource_UnsetFiltersAreNotSent(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockReleaseClient(ctrl)
	mock.EXPECT().GetReleases(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args releaseapi.GetReleasesArgs) (*releaseapi.GetReleasesResponseValue, error) {
			assert.Nil(t, args.DefinitionId)
			assert.Nil(t, args.StatusFilter)
			assert.Nil(t, args.MinCreatedTime)
			assert.Nil(t, args.QueryOrder)
			assert.Nil(t, args.IsDeleted)
			assert.Nil(t, args.TagFilter)
			assert.Nil(t, args.ReleaseIdFilter)
			assert.Nil(t, args.ContinuationToken)
			return nil, nil
		},
	)
	resp, out := releasesRead(t, mock, releasesConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.NotNil(t, out.Releases)
	assert.Empty(t, out.Releases)
}

func TestReleasesDataSource_FollowsTheContinuationToken(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockReleaseClient(ctrl)
	var tokens []*int
	pages := []releaseapi.GetReleasesResponseValue{
		{Value: []releaseapi.Release{releasesSample(3, "r3"), releasesSample(2, "r2")}, ContinuationToken: "2"},
		{Value: []releaseapi.Release{releasesSample(1, "r1")}},
	}
	mock.EXPECT().GetReleases(gomock.Any(), gomock.Any()).Times(2).DoAndReturn(
		func(_ context.Context, args releaseapi.GetReleasesArgs) (*releaseapi.GetReleasesResponseValue, error) {
			tokens = append(tokens, args.ContinuationToken)
			page := pages[len(tokens)-1]
			return &page, nil
		},
	)

	resp, out := releasesRead(t, mock, releasesConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, out.Releases, 3)
	assert.Equal(t, int64(1), out.Releases[2].ID.ValueInt64())
	require.Len(t, tokens, 2)
	assert.Nil(t, tokens[0])
	require.NotNil(t, tokens[1])
	assert.Equal(t, 2, *tokens[1])
}

func TestReleasesDataSource_TopStopsPagingAndTruncates(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockReleaseClient(ctrl)
	mock.EXPECT().GetReleases(gomock.Any(), gomock.Any()).Times(1).DoAndReturn(
		func(_ context.Context, args releaseapi.GetReleasesArgs) (*releaseapi.GetReleasesResponseValue, error) {
			assert.Equal(t, 2, *args.Top, "the page size is capped at the remaining count")
			return &releaseapi.GetReleasesResponseValue{
				Value:             []releaseapi.Release{releasesSample(3, "r3"), releasesSample(2, "r2"), releasesSample(1, "r1")},
				ContinuationToken: "1",
			}, nil
		},
	)

	cfg := releasesConfig()
	cfg.Top = types.Int64Value(2)
	resp, out := releasesRead(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, out.Releases, 2)
}

func TestReleasesDataSource_RepeatedTokenIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockReleaseClient(ctrl)
	mock.EXPECT().GetReleases(gomock.Any(), gomock.Any()).Times(2).Return(
		&releaseapi.GetReleasesResponseValue{Value: []releaseapi.Release{releasesSample(1, "r1")}, ContinuationToken: "5"}, nil,
	)
	resp, _ := releasesRead(t, mock, releasesConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "twice")
}

func TestReleasesDataSource_NonNumericTokenIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockReleaseClient(ctrl)
	mock.EXPECT().GetReleases(gomock.Any(), gomock.Any()).Return(
		&releaseapi.GetReleasesResponseValue{ContinuationToken: "abc"}, nil,
	)
	resp, _ := releasesRead(t, mock, releasesConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "abc")
}

func TestReleasesDataSource_ServiceErrorIsADiagnostic(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockReleaseClient(ctrl)
	mock.EXPECT().GetReleases(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := releasesRead(t, mock, releasesConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestReleasesDataSource_InvalidTimeIsADiagnostic(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockReleaseClient(ctrl)
	cfg := releasesConfig()
	cfg.MinCreatedTime = types.StringValue("yesterday")
	resp, _ := releasesRead(t, mock, cfg)
	require.True(t, resp.Diagnostics.HasError())
}

func TestReleasesDataSource_IDDependsOnTheFilters(t *testing.T) {
	a, b := releasesConfig(), releasesConfig()
	assert.Equal(t, releasesID(&a), releasesID(&b))
	b.DefinitionID = types.Int64Value(4)
	assert.NotEqual(t, releasesID(&a), releasesID(&b))
	c := releasesConfig()
	c.ProjectID = types.StringValue("other")
	assert.NotEqual(t, releasesID(&a), releasesID(&c))
}

func TestReleasesRFC3339Validator(t *testing.T) {
	for value, ok := range map[string]bool{
		"2026-01-31T09:30:00Z":      true,
		"2026-01-31T09:30:00+02:00": true,
		"2026-01-31":                false,
		"yesterday":                 false,
		"":                          false,
	} {
		resp := &validator.StringResponse{}
		releasesRFC3339Validator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		assert.Equal(t, ok, !resp.Diagnostics.HasError(), "%q", value)
	}
	resp := &validator.StringResponse{}
	releasesRFC3339Validator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringNull()}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "null passes")
}

func TestReleasesDataSource_UnconfiguredClientIsADiagnostic(t *testing.T) {
	d := &releasesDataSource{}
	resp := &datasource.ReadResponse{}
	d.Read(context.Background(), datasource.ReadRequest{}, resp)
	require.True(t, resp.Diagnostics.HasError())
}
