//go:build all || build

package build

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func buildsDSTestRead(t *testing.T, bc build.Client, overrides map[string]tftypes.Value) (*datasource.ReadResponse, buildsDataModel) {
	t.Helper()
	ds := NewBuildsDataSource().(*BuildsDataSource)
	ds.client = &client.AggregatedClient{BuildClient: bc, Ctx: context.Background()}
	resp := buildListDSTestRead(t, ds, overrides)
	var model buildsDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &model).HasError())
	}
	return resp, model
}

func TestBuildsDataSource_Metadata(t *testing.T) {
	resp := &datasource.MetadataResponse{}
	NewBuildsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, resp)
	assert.Equal(t, "betterado_builds", resp.TypeName)
}

func TestBuildsDataSource_Schema(t *testing.T) {
	resp := &datasource.SchemaResponse{}
	NewBuildsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	attrs := resp.Schema.Attributes
	assert.True(t, attrs["project_id"].IsRequired())
	for _, filter := range []string{
		"definition_ids", "queue_ids", "build_ids", "build_number", "min_time", "max_time", "requested_for",
		"reason_filter", "status_filter", "result_filter", "tag_filters", "branch_name", "repository_id",
		"repository_type", "top", "max_builds_per_definition", "deleted_filter", "query_order",
	} {
		a, ok := attrs[filter]
		require.True(t, ok, "filter %q must exist", filter)
		assert.True(t, a.IsOptional(), "%s must be Optional", filter)
		assert.False(t, a.IsComputed(), "%s must not be Computed", filter)
	}
	assert.True(t, attrs["builds"].IsComputed())
}

// buildsDSTestStringValidators runs every string validator of the named attribute on the value.
func buildsDSTestStringValid(t *testing.T, attr, value string) bool {
	t.Helper()
	resp := &datasource.SchemaResponse{}
	NewBuildsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, resp)
	a, ok := resp.Schema.Attributes[attr].(interface{ StringValidators() []validator.String })
	require.True(t, ok, "%s must be a string attribute", attr)
	for _, v := range a.StringValidators() {
		r := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, r)
		if r.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func TestBuildsDataSource_FilterValidators(t *testing.T) {
	for attr, good := range map[string]string{
		"reason_filter": "manual", "status_filter": "completed", "result_filter": "partiallySucceeded",
		"deleted_filter": "includeDeleted", "query_order": "queueTimeDescending",
		"min_time": "2026-01-02T03:04:05Z", "max_time": "2026-01-02T03:04:05+02:00",
	} {
		assert.True(t, buildsDSTestStringValid(t, attr, good), "%s accepts %q", attr, good)
	}
	for attr, bad := range map[string]string{
		"reason_filter": "Manual", "status_filter": "done", "result_filter": "success",
		"deleted_filter": "yes", "query_order": "newest", "min_time": "yesterday", "max_time": "2026-01-02",
		"build_number": "", "branch_name": "", "repository_id": "", "repository_type": "", "requested_for": "",
	} {
		assert.False(t, buildsDSTestStringValid(t, attr, bad), "%s rejects %q", attr, bad)
	}
}

func TestBuildsDataSource_ReadFlattensBuilds(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	bc := azdosdkmocks.NewMockBuildClient(ctrl)

	queued := time.Date(2026, 12, 4, 11, 50, 23, 0, time.UTC)
	finished := queued.Add(20 * time.Second)
	status, result, reason := build.BuildStatusValues.Completed, build.BuildResultValues.Succeeded, build.BuildReasonValues.Manual
	priority := build.QueuePriorityValues.Normal
	bc.EXPECT().GetBuilds(gomock.Any(), gomock.Any()).Return(&build.GetBuildsResponseValue{Value: []build.Build{
		{
			Id: converter.Int(175), BuildNumber: converter.String("20261204.1"), BuildNumberRevision: converter.Int(1),
			Status: &status, Result: &result, Reason: &reason, Priority: &priority,
			SourceBranch: converter.String("refs/heads/main"), SourceVersion: converter.String("2d05600c"),
			QueueTime: &azuredevops.Time{Time: queued}, FinishTime: &azuredevops.Time{Time: finished},
			Definition: &build.DefinitionReference{Id: converter.Int(1525), Name: converter.String("pipeline"), Path: converter.String(`\`)},
			Project:    &core.TeamProjectReference{Id: converter.UUID("6ddb680c-093d-4953-9561-2266eb7af800")},
			RequestedFor: &webapi.IdentityRef{
				DisplayName: converter.String("Alex Contoso"), Id: converter.String("user-1"),
			},
			RequestedBy: &webapi.IdentityRef{DisplayName: converter.String("Build Service")},
			Repository: &build.BuildRepository{
				Id: converter.String("repo-1"), Type: converter.String("TfsGit"), Name: converter.String("web"), Url: converter.String("https://x/web"),
			},
			Tags:               &[]string{"nightly", "release"},
			TriggerInfo:        &map[string]string{"ci.sourceBranch": "refs/heads/main"},
			KeepForever:        converter.Bool(true),
			Deleted:            converter.Bool(false),
			Parameters:         converter.String(`{"k":"v"}`),
			TemplateParameters: &map[string]string{"env": "prod"},
		},
		{Id: converter.Int(174)},
	}}, nil)

	resp, model := buildsDSTestRead(t, bc, map[string]tftypes.Value{"project_id": buildListDSTestString("proj-1")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj-1", model.ID.ValueString())
	require.Len(t, model.Builds, 2)

	b := model.Builds[0]
	assert.Equal(t, int64(175), b.ID.ValueInt64())
	assert.Equal(t, "20261204.1", b.BuildNumber.ValueString())
	assert.Equal(t, int64(1), b.BuildNumberRevision.ValueInt64())
	assert.Equal(t, "completed", b.Status.ValueString())
	assert.Equal(t, "succeeded", b.Result.ValueString())
	assert.Equal(t, "manual", b.Reason.ValueString())
	assert.Equal(t, "normal", b.Priority.ValueString())
	assert.Equal(t, "refs/heads/main", b.SourceBranch.ValueString())
	assert.Equal(t, "2d05600c", b.SourceVersion.ValueString())
	assert.Equal(t, "2026-12-04T11:50:23Z", b.QueueTime.ValueString())
	assert.Equal(t, "2026-12-04T11:50:43Z", b.FinishTime.ValueString())
	assert.True(t, b.StartTime.IsNull(), "a build that has not started has no start time")
	assert.Equal(t, int64(1525), b.DefinitionID.ValueInt64())
	assert.Equal(t, "pipeline", b.DefinitionName.ValueString())
	assert.Equal(t, `\`, b.DefinitionPath.ValueString())
	assert.Equal(t, "6ddb680c-093d-4953-9561-2266eb7af800", b.ProjectID.ValueString())
	assert.Equal(t, "Alex Contoso", b.RequestedFor.ValueString())
	assert.Equal(t, "user-1", b.RequestedForID.ValueString())
	assert.Equal(t, "Build Service", b.RequestedBy.ValueString())
	assert.Equal(t, "repo-1", b.RepositoryID.ValueString())
	assert.Equal(t, "TfsGit", b.RepositoryType.ValueString())
	assert.Equal(t, "web", b.RepositoryName.ValueString())
	assert.Equal(t, "https://x/web", b.RepositoryURL.ValueString())
	require.Len(t, b.Tags, 2)
	assert.Equal(t, "nightly", b.Tags[0].ValueString())
	assert.Equal(t, "refs/heads/main", b.TriggerInfo["ci.sourceBranch"].ValueString())
	assert.Equal(t, "prod", b.TemplateParameters["env"].ValueString())
	assert.True(t, b.KeepForever.ValueBool())
	assert.False(t, b.Deleted.ValueBool())
	assert.Equal(t, `{"k":"v"}`, b.Parameters.ValueString())

	sparse := model.Builds[1]
	assert.Equal(t, int64(174), sparse.ID.ValueInt64())
	assert.True(t, sparse.BuildNumber.IsNull())
	assert.True(t, sparse.DefinitionID.IsNull())
	assert.Empty(t, sparse.Tags)
}

func TestBuildsDataSource_ReadPassesEveryFilter(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	bc := azdosdkmocks.NewMockBuildClient(ctrl)

	min := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	max := time.Date(2026, 2, 2, 3, 4, 5, 0, time.UTC)
	reason, status, result := build.BuildReasonValues.PullRequest, build.BuildStatusValues.Completed, build.BuildResultValues.Failed
	deleted, order := build.QueryDeletedOptionValues.IncludeDeleted, build.BuildQueryOrderValues.QueueTimeAscending
	bc.EXPECT().GetBuilds(gomock.Any(), build.GetBuildsArgs{
		Project:                converter.String("proj-1"),
		Definitions:            &[]int{3, 7},
		Queues:                 &[]int{9},
		BuildIds:               &[]int{100, 200},
		BuildNumber:            converter.String("2026*"),
		MinTime:                &azuredevops.Time{Time: min},
		MaxTime:                &azuredevops.Time{Time: max},
		RequestedFor:           converter.String("alex@contoso.example"),
		ReasonFilter:           &reason,
		StatusFilter:           &status,
		ResultFilter:           &result,
		TagFilters:             &[]string{"a", "b"},
		BranchName:             converter.String("refs/heads/main"),
		RepositoryId:           converter.String("repo-1"),
		RepositoryType:         converter.String("TfsGit"),
		Top:                    converter.Int(10),
		MaxBuildsPerDefinition: converter.Int(2),
		DeletedFilter:          &deleted,
		QueryOrder:             &order,
	}).Return(&build.GetBuildsResponseValue{Value: []build.Build{{Id: converter.Int(1)}}}, nil)

	strSet := func(v ...string) tftypes.Value {
		vals := make([]tftypes.Value, len(v))
		for i, s := range v {
			vals[i] = tftypes.NewValue(tftypes.String, s)
		}
		return buildListDSTestSet(tftypes.String, vals...)
	}
	intSet := func(v ...int64) tftypes.Value {
		vals := make([]tftypes.Value, len(v))
		for i, n := range v {
			vals[i] = tftypes.NewValue(tftypes.Number, n)
		}
		return buildListDSTestSet(tftypes.Number, vals...)
	}
	resp, model := buildsDSTestRead(t, bc, map[string]tftypes.Value{
		"project_id":                buildListDSTestString("proj-1"),
		"definition_ids":            intSet(7, 3),
		"queue_ids":                 intSet(9),
		"build_ids":                 intSet(200, 100),
		"build_number":              buildListDSTestString("2026*"),
		"min_time":                  buildListDSTestString("2026-01-02T03:04:05Z"),
		"max_time":                  buildListDSTestString("2026-02-02T03:04:05Z"),
		"requested_for":             buildListDSTestString("alex@contoso.example"),
		"reason_filter":             buildListDSTestString("pullRequest"),
		"status_filter":             buildListDSTestString("completed"),
		"result_filter":             buildListDSTestString("failed"),
		"tag_filters":               strSet("b", "a"),
		"branch_name":               buildListDSTestString("refs/heads/main"),
		"repository_id":             buildListDSTestString("repo-1"),
		"repository_type":           buildListDSTestString("TfsGit"),
		"top":                       buildListDSTestInt(10),
		"max_builds_per_definition": buildListDSTestInt(2),
		"deleted_filter":            buildListDSTestString("includeDeleted"),
		"query_order":               buildListDSTestString("queueTimeAscending"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, model.Builds, 1)
}

func TestBuildsDataSource_FollowsContinuationTokens(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	bc := azdosdkmocks.NewMockBuildClient(ctrl)
	gomock.InOrder(
		bc.EXPECT().GetBuilds(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a build.GetBuildsArgs) (*build.GetBuildsResponseValue, error) {
			assert.Nil(t, a.ContinuationToken)
			return &build.GetBuildsResponseValue{Value: []build.Build{{Id: converter.Int(3)}, {Id: converter.Int(2)}}, ContinuationToken: "tok-1"}, nil
		}),
		bc.EXPECT().GetBuilds(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a build.GetBuildsArgs) (*build.GetBuildsResponseValue, error) {
			require.NotNil(t, a.ContinuationToken)
			assert.Equal(t, "tok-1", *a.ContinuationToken)
			return &build.GetBuildsResponseValue{Value: []build.Build{{Id: converter.Int(1)}}}, nil
		}),
	)
	resp, model := buildsDSTestRead(t, bc, map[string]tftypes.Value{"project_id": buildListDSTestString("p")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, model.Builds, 3)
	assert.Equal(t, int64(1), model.Builds[2].ID.ValueInt64())
}

func TestBuildsDataSource_TopCapsAcrossPages(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	bc := azdosdkmocks.NewMockBuildClient(ctrl)
	gomock.InOrder(
		bc.EXPECT().GetBuilds(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a build.GetBuildsArgs) (*build.GetBuildsResponseValue, error) {
			require.NotNil(t, a.Top)
			assert.Equal(t, 3, *a.Top)
			return &build.GetBuildsResponseValue{Value: []build.Build{{Id: converter.Int(5)}, {Id: converter.Int(4)}}, ContinuationToken: "tok-1"}, nil
		}),
		bc.EXPECT().GetBuilds(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a build.GetBuildsArgs) (*build.GetBuildsResponseValue, error) {
			require.NotNil(t, a.Top)
			assert.Equal(t, 1, *a.Top, "only the missing builds are asked for")
			return &build.GetBuildsResponseValue{Value: []build.Build{{Id: converter.Int(3)}, {Id: converter.Int(2)}}, ContinuationToken: "tok-2"}, nil
		}),
	)
	resp, model := buildsDSTestRead(t, bc, map[string]tftypes.Value{
		"project_id": buildListDSTestString("p"),
		"top":        buildListDSTestInt(3),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, model.Builds, 3, "never more than top, whatever a page returns")
}

func TestBuildsDataSource_RepeatedContinuationTokenIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	bc := azdosdkmocks.NewMockBuildClient(ctrl)
	bc.EXPECT().GetBuilds(gomock.Any(), gomock.Any()).Return(
		&build.GetBuildsResponseValue{Value: []build.Build{{Id: converter.Int(1)}}, ContinuationToken: "same"}, nil,
	).Times(2)
	resp, _ := buildsDSTestRead(t, bc, map[string]tftypes.Value{"project_id": buildListDSTestString("p")})
	require.True(t, resp.Diagnostics.HasError(), "a token the service repeats would loop for ever")
}

func TestBuildsDataSource_ReadEmpty(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	bc := azdosdkmocks.NewMockBuildClient(ctrl)
	bc.EXPECT().GetBuilds(gomock.Any(), gomock.Any()).Return(&build.GetBuildsResponseValue{}, nil)
	resp, model := buildsDSTestRead(t, bc, map[string]tftypes.Value{"project_id": buildListDSTestString("p")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.NotNil(t, model.Builds, "no builds is an empty list, not null")
	assert.Empty(t, model.Builds)
}

func TestBuildsDataSource_ReadError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	bc := azdosdkmocks.NewMockBuildClient(ctrl)
	bc.EXPECT().GetBuilds(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := buildsDSTestRead(t, bc, map[string]tftypes.Value{"project_id": buildListDSTestString("p")})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestBuildsDataSource_ReadRejectsAnUnparsableTime(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	bc := azdosdkmocks.NewMockBuildClient(ctrl)
	resp, _ := buildsDSTestRead(t, bc, map[string]tftypes.Value{
		"project_id": buildListDSTestString("p"),
		"min_time":   buildListDSTestString("yesterday"),
	})
	require.True(t, resp.Diagnostics.HasError(), "no request may be sent with a time the provider cannot read")
}
