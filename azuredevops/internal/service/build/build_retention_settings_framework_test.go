//go:build all || build

package build

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func build03Rule(minimum, maximum, value int) *build.RetentionSetting {
	return &build.RetentionSetting{Min: &minimum, Max: &maximum, Value: &value}
}

// build03Settings is a project's settings as the API reports them.
func build03Settings(runs, artifacts, pullRequests, branches int) *build.ProjectRetentionSetting {
	return &build.ProjectRetentionSetting{
		PurgeRuns:                    build03Rule(30, 731, runs),
		PurgeArtifacts:               build03Rule(1, 60, artifacts),
		PurgePullRequestRuns:         build03Rule(1, 30, pullRequests),
		RetainRunsPerProtectedBranch: build03Rule(0, 50, branches),
	}
}

// build03SettingsModel is a plan or state model with all values unknown or null.
func build03SettingsModel(project string, value types.Int64) buildRetentionSettingsModel {
	return buildRetentionSettingsModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue(project),
		PurgeRuns: value, PurgeRunsMin: types.Int64Unknown(), PurgeRunsMax: types.Int64Unknown(),
		PurgeArtifacts: types.Int64Unknown(), PurgeArtifactsMin: types.Int64Unknown(), PurgeArtifactsMax: types.Int64Unknown(),
		PurgePullRequestRuns: types.Int64Unknown(), PurgePullRequestRunsMin: types.Int64Unknown(), PurgePullRequestRunsMax: types.Int64Unknown(),
		RetainRunsPerProtectedBranch: types.Int64Unknown(), RetainRunsPerProtectedBranchMin: types.Int64Unknown(), RetainRunsPerProtectedBranchMax: types.Int64Unknown(),
	}
}

func build03FastRetentionPolling(t *testing.T) {
	t.Helper()
	interval, timeout := buildRetentionPollInterval, buildRetentionPollTimeout
	buildRetentionPollInterval, buildRetentionPollTimeout = time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { buildRetentionPollInterval, buildRetentionPollTimeout = interval, timeout })
}

func TestBuildRetentionSettingsResource_Schema(t *testing.T) {
	s := build03ResourceSchema(t, NewBuildRetentionSettingsResource())
	assert.True(t, s.Attributes["project_id"].IsRequired())
	for _, rule := range buildRetentionSettingsRules {
		a := s.Attributes[rule.name]
		require.NotNil(t, a, rule.name)
		assert.True(t, a.IsOptional(), rule.name)
		assert.True(t, a.IsComputed(), rule.name)
		for _, bound := range []string{"_min", "_max"} {
			b := s.Attributes[rule.name+bound]
			require.NotNil(t, b, rule.name+bound)
			assert.True(t, b.IsComputed())
			assert.False(t, b.IsOptional())
		}
	}
	d := build03DataSourceSchema(t, NewBuildRetentionSettingsDataSource())
	assert.True(t, d.Attributes["project_id"].IsRequired())
	assert.True(t, d.Attributes["purge_runs_max"].IsComputed())
}

func TestBuildRetentionValues_UpdateModelSendsOnlySetValues(t *testing.T) {
	runs := 45
	body := buildRetentionValues{PurgeRuns: &runs}.updateModel()
	require.NotNil(t, body.RunRetention)
	assert.Equal(t, 45, *body.RunRetention.Value)
	assert.Nil(t, body.ArtifactsRetention)
	assert.Nil(t, body.PullRequestRunRetention)
	assert.Nil(t, body.RetainRunsPerProtectedBranch)
}

func TestBuildRetentionValues_Matches(t *testing.T) {
	runs, other := 45, 46
	got := build03Settings(45, 30, 10, 3)
	assert.True(t, buildRetentionValues{PurgeRuns: &runs}.matches(got))
	assert.False(t, buildRetentionValues{PurgeRuns: &other}.matches(got))
	assert.False(t, buildRetentionValues{PurgeRuns: &runs}.matches(nil))
	assert.True(t, buildRetentionValues{}.matches(got), "no value set is trivially shown")
}

func build03SettingsCreate(t *testing.T, env build03Env, plan buildRetentionSettingsModel) (*resource.CreateResponse, buildRetentionSettingsModel) {
	t.Helper()
	r := &BuildRetentionSettingsResource{client: env.client}
	s := build03ResourceSchema(t, r)
	resp := &resource.CreateResponse{State: build03EmptyState(s)}
	build03InitPrivate(resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: build03Plan(t, s, &plan)}, resp)
	var out buildRetentionSettingsModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func TestBuildRetentionSettingsResource_CreateSetsValuesAndFillsBounds(t *testing.T) {
	build03FastRetentionPolling(t)
	env := build03NewEnv(t)
	gomock.InOrder(
		env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(30, 30, 10, 3), nil),
		env.mock.EXPECT().UpdateRetentionSettings(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args build.UpdateRetentionSettingsArgs) (*build.ProjectRetentionSetting, error) {
				assert.Equal(t, 45, *args.UpdateModel.RunRetention.Value)
				assert.Nil(t, args.UpdateModel.ArtifactsRetention, "an unset value is not sent")
				return build03Settings(45, 30, 10, 3), nil
			},
		),
		// Two consecutive reads must show the write before it counts as visible.
		env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(45, 30, 10, 3), nil).Times(2),
	)

	resp, got := build03SettingsCreate(t, env, build03SettingsModel("proj", types.Int64Value(45)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj", got.ID.ValueString())
	assert.Equal(t, int64(45), got.PurgeRuns.ValueInt64())
	assert.Equal(t, int64(731), got.PurgeRunsMax.ValueInt64())
	assert.Equal(t, int64(30), got.PurgeRunsMin.ValueInt64())
	assert.Equal(t, int64(30), got.PurgeArtifacts.ValueInt64(), "an unset value reads as the project's own")
	assert.Equal(t, int64(3), got.RetainRunsPerProtectedBranch.ValueInt64())
}

func TestBuildRetentionSettingsResource_CreateWaitsForAStaleRead(t *testing.T) {
	build03FastRetentionPolling(t)
	env := build03NewEnv(t)
	gomock.InOrder(
		env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(30, 30, 10, 3), nil),
		// The write answers with the new values, but the reads that follow are stale twice, then
		// current once, then stale again (a read served by another replica), then current twice.
		env.mock.EXPECT().UpdateRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(45, 30, 10, 3), nil),
		env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(30, 30, 10, 3), nil).Times(2),
		env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(45, 30, 10, 3), nil),
		env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(30, 30, 10, 3), nil),
		env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(45, 30, 10, 3), nil).Times(2),
	)

	resp, got := build03SettingsCreate(t, env, build03SettingsModel("proj", types.Int64Value(45)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, int64(45), got.PurgeRuns.ValueInt64())
}

func TestBuildRetentionSettingsResource_CreateTimesOutWhenTheValueNeverShows(t *testing.T) {
	build03FastRetentionPolling(t)
	env := build03NewEnv(t)
	env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(30, 30, 10, 3), nil).AnyTimes()
	env.mock.EXPECT().UpdateRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(30, 30, 10, 3), nil)

	resp, _ := build03SettingsCreate(t, env, build03SettingsModel("proj", types.Int64Value(45)))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the requested values")
}

func TestBuildRetentionSettingsResource_CreateWithNoValuesOnlyAdoptsTheCurrentOnes(t *testing.T) {
	env := build03NewEnv(t)
	env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(30, 30, 10, 3), nil)

	resp, got := build03SettingsCreate(t, env, build03SettingsModel("proj", types.Int64Unknown()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, int64(30), got.PurgeRuns.ValueInt64())
}

func TestBuildRetentionSettingsResource_DeleteRestoresThePriorValues(t *testing.T) {
	build03FastRetentionPolling(t)
	env := build03NewEnv(t)
	r := &BuildRetentionSettingsResource{client: env.client}
	s := build03ResourceSchema(t, r)

	// Create remembers the values the project had.
	gomock.InOrder(
		env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(30, 20, 10, 3), nil),
		env.mock.EXPECT().UpdateRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(45, 20, 10, 3), nil),
		env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(45, 20, 10, 3), nil).Times(2),
	)
	createResp, state := build03SettingsCreate(t, env, build03SettingsModel("proj", types.Int64Value(45)))
	require.False(t, createResp.Diagnostics.HasError(), "%v", createResp.Diagnostics)

	var sent *build.UpdateProjectRetentionSettingModel
	env.mock.EXPECT().UpdateRetentionSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.UpdateRetentionSettingsArgs) (*build.ProjectRetentionSetting, error) {
			sent = args.UpdateModel
			return build03Settings(30, 20, 10, 3), nil
		},
	)
	env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(30, 20, 10, 3), nil).Times(2)
	delResp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: build03State(t, s, &state), Private: createResp.Private}, delResp)

	require.False(t, delResp.Diagnostics.HasError(), "%v", delResp.Diagnostics)
	require.NotNil(t, sent)
	assert.Equal(t, 30, *sent.RunRetention.Value)
	assert.Equal(t, 20, *sent.ArtifactsRetention.Value)
	assert.Equal(t, 10, *sent.PullRequestRunRetention.Value)
	assert.Equal(t, 3, *sent.RetainRunsPerProtectedBranch.Value)
}

func TestBuildRetentionSettingsResource_DeleteOfAnImportedResourceLeavesTheSettings(t *testing.T) {
	env := build03NewEnv(t) // any API call fails the test: no mock expectation is set
	r := &BuildRetentionSettingsResource{client: env.client}
	s := build03ResourceSchema(t, r)
	state := build03SettingsModel("proj", types.Int64Value(45))
	state.ID = types.StringValue("proj")

	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: build03State(t, s, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestBuildRetentionSettingsResource_UpdateSendsTheChangedValue(t *testing.T) {
	build03FastRetentionPolling(t)
	env := build03NewEnv(t)
	r := &BuildRetentionSettingsResource{client: env.client}
	s := build03ResourceSchema(t, r)
	env.mock.EXPECT().UpdateRetentionSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.UpdateRetentionSettingsArgs) (*build.ProjectRetentionSetting, error) {
			assert.Equal(t, 60, *args.UpdateModel.RunRetention.Value)
			return build03Settings(60, 30, 10, 3), nil
		},
	)
	env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(60, 30, 10, 3), nil).Times(2)
	plan := build03SettingsModel("proj", types.Int64Value(60))
	plan.ID = types.StringValue("proj")

	resp := &resource.UpdateResponse{State: build03EmptyState(s)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: build03Plan(t, s, &plan), State: build03State(t, s, &plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildRetentionSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(60), got.PurgeRuns.ValueInt64())
}

func TestBuildRetentionSettingsResource_ReadShowsDriftAndReturnsErrors(t *testing.T) {
	env := build03NewEnv(t)
	r := &BuildRetentionSettingsResource{client: env.client}
	s := build03ResourceSchema(t, r)
	state := build03SettingsModel("proj", types.Int64Value(45))
	state.ID = types.StringValue("proj")

	env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(90, 30, 10, 3), nil)
	resp := &resource.ReadResponse{State: build03State(t, s, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: build03State(t, s, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildRetentionSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(90), got.PurgeRuns.ValueInt64())

	env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	errResp := &resource.ReadResponse{State: build03State(t, s, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: build03State(t, s, &state)}, errResp)
	require.True(t, errResp.Diagnostics.HasError())
	assert.False(t, errResp.State.Raw.IsNull(), "an error other than 404 must not remove the resource")

	env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(nil, build03NotFound())
	goneResp := &resource.ReadResponse{State: build03State(t, s, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: build03State(t, s, &state)}, goneResp)
	require.False(t, goneResp.Diagnostics.HasError())
	assert.True(t, goneResp.State.Raw.IsNull(), "a 404 means the project is gone")
}

func TestBuildRetentionSettingsDataSource_ReadsValuesAndBounds(t *testing.T) {
	env := build03NewEnv(t)
	env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(30, 30, 10, 3), nil)
	d := &BuildRetentionSettingsDataSource{client: env.client}
	s := build03DataSourceSchema(t, d)
	cfg := build03SettingsModel("proj", types.Int64Null())
	cfg.ID = types.StringNull()
	for _, p := range []*types.Int64{
		&cfg.PurgeRunsMin, &cfg.PurgeRunsMax, &cfg.PurgeArtifacts, &cfg.PurgeArtifactsMin, &cfg.PurgeArtifactsMax,
		&cfg.PurgePullRequestRuns, &cfg.PurgePullRequestRunsMin, &cfg.PurgePullRequestRunsMax,
		&cfg.RetainRunsPerProtectedBranch, &cfg.RetainRunsPerProtectedBranchMin, &cfg.RetainRunsPerProtectedBranchMax,
	} {
		*p = types.Int64Null()
	}

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: build03DataSourceConfig(t, s, &cfg)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildRetentionSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "proj", got.ID.ValueString())
	assert.Equal(t, int64(30), got.PurgeRuns.ValueInt64())
	assert.Equal(t, int64(731), got.PurgeRunsMax.ValueInt64())
	assert.Equal(t, int64(60), got.PurgeArtifactsMax.ValueInt64())
	assert.Equal(t, int64(50), got.RetainRunsPerProtectedBranchMax.ValueInt64())
}
