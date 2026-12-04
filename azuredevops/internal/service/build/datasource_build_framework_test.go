//go:build all || build

package build

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func build04BuildConfig() buildDataSourceModel {
	return buildDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), BuildID: types.Int64Null(),
		Definition: types.StringNull(), BranchName: types.StringNull(),
		Tags: types.ListNull(types.StringType),
	}
}

// build04Build is a completed run as the API reports it.
func build04Build(id int) *build.Build {
	at := func(m int) *azuredevops.Time {
		return &azuredevops.Time{Time: time.Date(2026, 7, 3, 6, m, 0, 0, time.UTC)}
	}
	status, result, reason, priority := build.BuildStatusValues.Completed, build.BuildResultValues.Succeeded, build.BuildReasonValues.Manual, build.QueuePriorityValues.Normal
	revision, definition := 3, 607
	return &build.Build{
		Id: &id, BuildNumber: build04StringPtr("20260703.1"), Status: &status, Result: &result, Reason: &reason, Priority: &priority,
		SourceBranch: build04StringPtr("refs/heads/main"), SourceVersion: build04StringPtr("abc123"),
		QueueTime: at(1), StartTime: at(2), FinishTime: at(3), LastChangedDate: at(4),
		KeepForever: build04Bool(false), RetainedByRelease: build04Bool(false), Deleted: build04Bool(false),
		Tags: build04Strings("nightly", "release"), Url: build04StringPtr("https://example.invalid/_apis/build/Builds/129"),
		Links: map[string]interface{}{"web": map[string]interface{}{"href": "https://example.invalid/_build/results?buildId=129"}},
		Definition: &build.DefinitionReference{
			Id: &definition, Name: build04StringPtr("pipeline"), Path: build04StringPtr(`\tf-acc-run`), Revision: &revision,
		},
		Repository:   &build.BuildRepository{Id: build04StringPtr("repo-id"), Type: build04StringPtr("TfsGit"), Name: build04StringPtr("repo")},
		RequestedFor: &webapi.IdentityRef{Id: build04StringPtr("u1"), DisplayName: build04StringPtr("Ada"), UniqueName: build04StringPtr("ada@example.invalid")},
	}
}

func build04BuildRead(t *testing.T, env build04Env, cfg buildDataSourceModel) (buildDataSourceModel, bool) {
	t.Helper()
	resp := build04DataSourceRead(t, &BuildDataSource{client: env.client}, &cfg)
	if resp.Diagnostics.HasError() {
		return buildDataSourceModel{}, false
	}
	var out buildDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	return out, true
}

func TestBuildDataSource_ReadsABuildByID(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetBuild(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetBuildArgs) (*build.Build, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, 129, *args.BuildId)
			return build04Build(129), nil
		},
	)
	cfg := build04BuildConfig()
	cfg.BuildID = types.Int64Value(129)

	got, ok := build04BuildRead(t, env, cfg)
	require.True(t, ok)
	assert.Equal(t, "proj/129", got.ID.ValueString())
	assert.Equal(t, int64(129), got.BuildID.ValueInt64())
	assert.Equal(t, "20260703.1", got.BuildNumber.ValueString())
	assert.Equal(t, "completed", got.Status.ValueString())
	assert.Equal(t, "succeeded", got.Result.ValueString())
	assert.Equal(t, "manual", got.Reason.ValueString())
	assert.Equal(t, "normal", got.Priority.ValueString())
	assert.Equal(t, "abc123", got.SourceVersion.ValueString())
	assert.Equal(t, "2026-07-03T06:02:00Z", got.StartTime.ValueString())
	assert.Equal(t, "2026-07-03T06:03:00Z", got.FinishTime.ValueString())
	assert.Equal(t, "https://example.invalid/_build/results?buildId=129", got.WebURL.ValueString())
	assert.Equal(t, int64(607), got.DefinitionID.ValueInt64())
	assert.Equal(t, int64(3), got.DefinitionRevision.ValueInt64())
	assert.Equal(t, `\tf-acc-run`, got.DefinitionPath.ValueString())
	assert.Equal(t, "TfsGit", got.RepositoryType.ValueString())
	assert.True(t, got.RepositoryURL.IsNull())
	require.NotNil(t, got.RequestedFor)
	assert.Equal(t, "Ada", got.RequestedFor.DisplayName.ValueString())
	assert.Nil(t, got.RequestedBy, "an identity the API did not return is null")
	var tags []string
	require.False(t, got.Tags.ElementsAs(context.Background(), &tags, false).HasError())
	assert.Equal(t, []string{"nightly", "release"}, tags)
	assert.False(t, got.KeepForever.ValueBool())
}

func TestBuildDataSource_ReadsTheLatestBuildOfADefinition(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetLatestBuild(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetLatestBuildArgs) (*build.Build, error) {
			assert.Equal(t, `\tf-acc-run\pipeline`, *args.Definition)
			require.NotNil(t, args.BranchName)
			assert.Equal(t, "refs/heads/main", *args.BranchName)
			return build04Build(130), nil
		},
	)
	cfg := build04BuildConfig()
	cfg.Definition = types.StringValue(`\tf-acc-run\pipeline`)
	cfg.BranchName = types.StringValue("refs/heads/main")

	got, ok := build04BuildRead(t, env, cfg)
	require.True(t, ok)
	assert.Equal(t, int64(130), got.BuildID.ValueInt64(), "the ID of the build found is reported")
	assert.Equal(t, "proj/130", got.ID.ValueString())
}

func TestBuildDataSource_NoTagsIsAnEmptyList(t *testing.T) {
	env := build04NewEnv(t)
	bare := build04Build(5)
	bare.Tags, bare.Definition, bare.Repository, bare.RequestedFor, bare.Links = nil, nil, nil, nil, nil
	env.mock.EXPECT().GetBuild(gomock.Any(), gomock.Any()).Return(bare, nil)
	cfg := build04BuildConfig()
	cfg.BuildID = types.Int64Value(5)

	got, ok := build04BuildRead(t, env, cfg)
	require.True(t, ok)
	assert.False(t, got.Tags.IsNull())
	assert.Empty(t, got.Tags.Elements())
	assert.True(t, got.DefinitionID.IsNull())
	assert.True(t, got.WebURL.IsNull())
	assert.Nil(t, got.RequestedFor)
}

func TestBuildDataSource_ReturnsErrors(t *testing.T) {
	cfg := build04BuildConfig()
	cfg.BuildID = types.Int64Value(5)

	env := build04NewEnv(t)
	env.mock.EXPECT().GetBuild(gomock.Any(), gomock.Any()).Return(nil, build04NotFound())
	_, ok := build04BuildRead(t, env, cfg)
	assert.False(t, ok, "a build that is not there is an error")

	env.mock.EXPECT().GetBuild(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	_, ok = build04BuildRead(t, env, cfg)
	assert.False(t, ok)

	env.mock.EXPECT().GetBuild(gomock.Any(), gomock.Any()).Return(&build.Build{}, nil)
	_, ok = build04BuildRead(t, env, cfg)
	assert.False(t, ok, "a response without a build ID is not a build")
}

func TestBuildDataSource_ConfigValidators(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*buildDataSourceModel)
		reject bool
	}{
		{"build id", func(m *buildDataSourceModel) { m.BuildID = types.Int64Value(5) }, false},
		{"definition", func(m *buildDataSourceModel) { m.Definition = types.StringValue("607") }, false},
		{"definition and branch", func(m *buildDataSourceModel) {
			m.Definition = types.StringValue("607")
			m.BranchName = types.StringValue("refs/heads/main")
		}, false},
		{"neither", func(*buildDataSourceModel) {}, true},
		{"both", func(m *buildDataSourceModel) {
			m.BuildID = types.Int64Value(5)
			m.Definition = types.StringValue("607")
		}, true},
		{"build id and branch", func(m *buildDataSourceModel) {
			m.BuildID = types.Int64Value(5)
			m.BranchName = types.StringValue("refs/heads/main")
		}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := build04BuildConfig()
			c.mutate(&cfg)
			d := &BuildDataSource{}
			s := build04DataSourceSchema(t, d)
			failed := false
			for _, v := range d.ConfigValidators(context.Background()) {
				resp := &datasource.ValidateConfigResponse{}
				v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: build04DataSourceConfig(t, s, &cfg)}, resp)
				failed = failed || resp.Diagnostics.HasError()
			}
			assert.Equal(t, c.reject, failed)
		})
	}
}
