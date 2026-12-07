//go:build all || build

package build

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func build04Strings(values ...string) *[]string { return &values }

func build04Int(v int) *int { return &v }

func build04Bool(v bool) *bool { return &v }

func build04Policy(days, minimum int, branches ...string) *build.RetentionPolicy {
	return &build.RetentionPolicy{
		Branches:              build04Strings(branches...),
		Artifacts:             build04Strings(),
		ArtifactTypesToDelete: build04Strings("FilePath", "SymbolStore"),
		DaysToKeep:            build04Int(days),
		MinimumToKeep:         build04Int(minimum),
		DeleteBuildRecord:     build04Bool(true),
		DeleteTestResults:     build04Bool(true),
	}
}

// build04Settings is the build settings as the API reports them.
func build04Settings(defaultDays, deletedDays int) *build.BuildSettings {
	return &build.BuildSettings{
		DaysToKeepDeletedBuildsBeforeDestroy: build04Int(deletedDays),
		DefaultRetentionPolicy:               build04Policy(defaultDays, 1, "+refs/heads/*"),
		MaximumRetentionPolicy:               build04Policy(30, 10, "+refs/heads/*"),
	}
}

func build04UnknownPolicy() types.Object { return types.ObjectUnknown(buildSettingsPolicyAttrTypes) }

// build04PolicyObject builds a policy object value with the given known values; everything else is unknown.
func build04PolicyObject(t *testing.T, days int64) types.Object {
	t.Helper()
	obj, diags := types.ObjectValue(buildSettingsPolicyAttrTypes, map[string]attr.Value{
		"branches":                 types.SetUnknown(types.StringType),
		"artifacts":                types.SetUnknown(types.StringType),
		"artifact_types_to_delete": types.SetUnknown(types.StringType),
		"days_to_keep":             types.Int64Value(days),
		"minimum_to_keep":          types.Int64Unknown(),
		"delete_build_record":      types.BoolUnknown(),
		"delete_test_results":      types.BoolUnknown(),
	})
	require.False(t, diags.HasError(), "%v", diags)
	return obj
}

// build04SettingsPlan is a plan with the project (or none) and the default policy days set.
func build04SettingsPlan(t *testing.T, project types.String, defaultDays types.Int64) buildSettingsModel {
	t.Helper()
	plan := buildSettingsModel{
		ID: types.StringUnknown(), ProjectID: project,
		DaysToKeepDeletedBuildsBeforeDestroy: types.Int64Unknown(),
		DefaultRetentionPolicy:               build04UnknownPolicy(),
		MaximumRetentionPolicy:               build04UnknownPolicy(),
	}
	if !defaultDays.IsNull() && !defaultDays.IsUnknown() {
		plan.DefaultRetentionPolicy = build04PolicyObject(t, defaultDays.ValueInt64())
	}
	return plan
}

func build04FastSettingsPolling(t *testing.T) {
	t.Helper()
	interval, timeout := buildSettingsPollInterval, buildSettingsPollTimeout
	buildSettingsPollInterval, buildSettingsPollTimeout = time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { buildSettingsPollInterval, buildSettingsPollTimeout = interval, timeout })
}

func TestBuildSettings_Schemas(t *testing.T) {
	s := build04ResourceSchema(t, NewBuildSettingsResource())
	assert.True(t, s.Attributes["project_id"].IsRequired())
	policy, ok := s.Attributes["default_retention_policy"].(schema.SingleNestedAttribute)
	require.True(t, ok)
	for _, name := range []string{"days_to_keep", "minimum_to_keep"} {
		assert.True(t, policy.Attributes[name].IsOptional(), name)
	}
	for _, name := range []string{"branches", "artifacts", "artifact_types_to_delete", "delete_build_record", "delete_test_results"} {
		assert.False(t, policy.Attributes[name].IsOptional(), name+" is read-only: the service ignores a write")
		assert.True(t, policy.Attributes[name].IsComputed(), name)
	}
	for _, name := range []string{"days_to_keep_deleted_builds_before_destroy", "default_retention_policy", "maximum_retention_policy"} {
		a := s.Attributes[name]
		require.NotNil(t, a, name)
		assert.True(t, a.IsOptional(), name)
		assert.True(t, a.IsComputed(), name)
	}
	d := build04DataSourceSchema(t, NewBuildSettingsDataSource())
	assert.True(t, d.Attributes["project_id"].IsOptional())
	assert.True(t, d.Attributes["default_retention_policy"].IsComputed())
	assert.False(t, d.Attributes["default_retention_policy"].IsOptional())
}

func TestBuildSettingsMerge_KeepsWhatThePlanLeavesUnset(t *testing.T) {
	current := build04Settings(10, 30)
	plan := build04SettingsPlan(t, types.StringValue("proj"), types.Int64Value(15))

	merged, diags := buildSettingsMerge(context.Background(), current, plan)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, 15, *merged.DefaultRetentionPolicy.DaysToKeep, "the planned value is sent")
	assert.Equal(t, 1, *merged.DefaultRetentionPolicy.MinimumToKeep, "an unset value keeps the current one")
	assert.Equal(t, []string{"+refs/heads/*"}, *merged.DefaultRetentionPolicy.Branches, "the read-only values are sent as they are")
	assert.True(t, *merged.DefaultRetentionPolicy.DeleteBuildRecord)
	assert.Equal(t, 30, *merged.DaysToKeepDeletedBuildsBeforeDestroy)
	assert.Equal(t, 30, *merged.MaximumRetentionPolicy.DaysToKeep)
	assert.Equal(t, 10, *current.DefaultRetentionPolicy.DaysToKeep, "the current settings are not modified")
}

func TestBuildSettingsShows(t *testing.T) {
	want := build04Settings(15, 30)
	assert.True(t, buildSettingsShows(want, build04Settings(15, 30)))
	assert.False(t, buildSettingsShows(want, build04Settings(10, 30)))
	assert.False(t, buildSettingsShows(want, nil))
	assert.True(t, buildSettingsShows(&build.BuildSettings{}, build04Settings(10, 30)), "no value set is trivially shown")

	readOnlyDrift := build04Settings(15, 30)
	readOnlyDrift.DefaultRetentionPolicy.Branches = build04Strings("+refs/heads/other")
	readOnlyDrift.DefaultRetentionPolicy.DeleteBuildRecord = build04Bool(false)
	assert.True(t, buildSettingsShows(want, readOnlyDrift), "the values the service ignores on write are not compared")

	otherMax := build04Settings(15, 30)
	otherMax.MaximumRetentionPolicy.MinimumToKeep = build04Int(11)
	assert.False(t, buildSettingsShows(want, otherMax), "the maximum policy's writable values are compared")
}

func build04SettingsCreate(t *testing.T, env build04Env, plan buildSettingsModel) (*resource.CreateResponse, buildSettingsModel) {
	t.Helper()
	r := &BuildSettingsResource{client: env.client}
	s := build04ResourceSchema(t, r)
	resp := &resource.CreateResponse{State: build04EmptyState(s)}
	build04InitPrivate(resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: build04Plan(t, s, &plan)}, resp)
	var out buildSettingsModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func TestBuildSettingsResource_CreateWritesTheMergedSettings(t *testing.T) {
	build04FastSettingsPolling(t)
	env := build04NewEnv(t)
	gomock.InOrder(
		env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args build.GetBuildSettingsArgs) (*build.BuildSettings, error) {
				require.NotNil(t, args.Project)
				assert.Equal(t, "proj", *args.Project)
				return build04Settings(10, 30), nil
			},
		),
		env.mock.EXPECT().UpdateBuildSettings(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args build.UpdateBuildSettingsArgs) (*build.BuildSettings, error) {
				assert.Equal(t, "proj", *args.Project)
				assert.Equal(t, 15, *args.Settings.DefaultRetentionPolicy.DaysToKeep)
				assert.Equal(t, 1, *args.Settings.DefaultRetentionPolicy.MinimumToKeep, "an unset value is sent as it is")
				return build04Settings(15, 30), nil
			},
		),
		// Two consecutive reads must show the write before it counts as visible.
		env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(15, 30), nil).Times(2),
	)

	resp, got := build04SettingsCreate(t, env, build04SettingsPlan(t, types.StringValue("proj"), types.Int64Value(15)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj", got.ID.ValueString())
	assert.Equal(t, int64(30), got.DaysToKeepDeletedBuildsBeforeDestroy.ValueInt64(), "an unset value reads as the current one")
	var def buildSettingsPolicyModel
	require.False(t, got.DefaultRetentionPolicy.As(context.Background(), &def, build04ObjectOptions).HasError())
	assert.Equal(t, int64(15), def.DaysToKeep.ValueInt64())
	assert.Equal(t, int64(1), def.MinimumToKeep.ValueInt64())
	assert.True(t, def.DeleteBuildRecord.ValueBool())
	assert.Equal(t, 1, len(def.Branches.Elements()))
}

func TestBuildSettingsResource_CreateWaitsForAStaleRead(t *testing.T) {
	build04FastSettingsPolling(t)
	env := build04NewEnv(t)
	gomock.InOrder(
		env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(10, 30), nil),
		// The write answers with the new values, but the reads that follow are stale twice, then
		// current once, then stale again (a read served by another replica), then current twice.
		env.mock.EXPECT().UpdateBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(15, 30), nil),
		env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(10, 30), nil).Times(2),
		env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(15, 30), nil),
		env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(10, 30), nil),
		env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(15, 30), nil).Times(2),
	)

	resp, got := build04SettingsCreate(t, env, build04SettingsPlan(t, types.StringValue("proj"), types.Int64Value(15)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var def buildSettingsPolicyModel
	require.False(t, got.DefaultRetentionPolicy.As(context.Background(), &def, build04ObjectOptions).HasError())
	assert.Equal(t, int64(15), def.DaysToKeep.ValueInt64())
}

func TestBuildSettingsResource_CreateTimesOutWhenTheValueNeverShows(t *testing.T) {
	build04FastSettingsPolling(t)
	env := build04NewEnv(t)
	env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(10, 30), nil).AnyTimes()
	env.mock.EXPECT().UpdateBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(10, 30), nil)

	resp, _ := build04SettingsCreate(t, env, build04SettingsPlan(t, types.StringValue("proj"), types.Int64Value(15)))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the requested values")
}

func TestBuildSettingsResource_CreateWithNoValuesOnlyAdoptsTheCurrentOnes(t *testing.T) {
	env := build04NewEnv(t) // an UpdateBuildSettings call fails the test: no expectation is set
	env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetBuildSettingsArgs) (*build.BuildSettings, error) {
			assert.Nil(t, args.Project, "no project reads the organisation-wide settings")
			return build04Settings(10, 30), nil
		},
	)

	resp, got := build04SettingsCreate(t, env, build04SettingsPlan(t, types.StringNull(), types.Int64Unknown()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, buildSettingsOrganizationID, got.ID.ValueString())
	assert.Equal(t, int64(30), got.DaysToKeepDeletedBuildsBeforeDestroy.ValueInt64())
}

func TestBuildSettingsResource_DeleteRestoresThePriorSettings(t *testing.T) {
	build04FastSettingsPolling(t)
	env := build04NewEnv(t)
	r := &BuildSettingsResource{client: env.client}
	s := build04ResourceSchema(t, r)

	gomock.InOrder(
		env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(10, 30), nil),
		env.mock.EXPECT().UpdateBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(15, 30), nil),
		env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(15, 30), nil).Times(2),
	)
	createResp, state := build04SettingsCreate(t, env, build04SettingsPlan(t, types.StringValue("proj"), types.Int64Value(15)))
	require.False(t, createResp.Diagnostics.HasError(), "%v", createResp.Diagnostics)

	var sent *build.BuildSettings
	env.mock.EXPECT().UpdateBuildSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.UpdateBuildSettingsArgs) (*build.BuildSettings, error) {
			sent = args.Settings
			return build04Settings(10, 30), nil
		},
	)
	env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(10, 30), nil).Times(2)
	delResp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: build04State(t, s, &state), Private: createResp.Private}, delResp)

	require.False(t, delResp.Diagnostics.HasError(), "%v", delResp.Diagnostics)
	require.NotNil(t, sent)
	assert.Equal(t, 10, *sent.DefaultRetentionPolicy.DaysToKeep, "the settings from before Terraform took them over")
	assert.Equal(t, 30, *sent.DaysToKeepDeletedBuildsBeforeDestroy)
}

func TestBuildSettingsResource_DeleteOfAnImportedResourceLeavesTheSettings(t *testing.T) {
	env := build04NewEnv(t) // any API call fails the test: no mock expectation is set
	r := &BuildSettingsResource{client: env.client}
	s := build04ResourceSchema(t, r)
	state := build04SettingsPlan(t, types.StringValue("proj"), types.Int64Unknown())
	state.ID = types.StringValue("proj")

	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: build04State(t, s, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestBuildSettingsResource_UpdateSendsTheChangedValue(t *testing.T) {
	build04FastSettingsPolling(t)
	env := build04NewEnv(t)
	r := &BuildSettingsResource{client: env.client}
	s := build04ResourceSchema(t, r)
	gomock.InOrder(
		env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(15, 30), nil),
		env.mock.EXPECT().UpdateBuildSettings(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args build.UpdateBuildSettingsArgs) (*build.BuildSettings, error) {
				assert.Equal(t, 20, *args.Settings.DefaultRetentionPolicy.DaysToKeep)
				return build04Settings(20, 30), nil
			},
		),
		env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(20, 30), nil).Times(2),
	)
	plan := build04SettingsPlan(t, types.StringValue("proj"), types.Int64Value(20))
	plan.ID = types.StringValue("proj")

	resp := &resource.UpdateResponse{State: build04EmptyState(s)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: build04Plan(t, s, &plan), State: build04State(t, s, &plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	var def buildSettingsPolicyModel
	require.False(t, got.DefaultRetentionPolicy.As(context.Background(), &def, build04ObjectOptions).HasError())
	assert.Equal(t, int64(20), def.DaysToKeep.ValueInt64())
}

func TestBuildSettingsResource_ReadShowsDriftAndReturnsErrors(t *testing.T) {
	env := build04NewEnv(t)
	r := &BuildSettingsResource{client: env.client}
	s := build04ResourceSchema(t, r)
	state := build04SettingsPlan(t, types.StringValue("proj"), types.Int64Unknown())
	state.ID = types.StringValue("proj")

	env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(25, 30), nil)
	resp := &resource.ReadResponse{State: build04State(t, s, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: build04State(t, s, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	var def buildSettingsPolicyModel
	require.False(t, got.DefaultRetentionPolicy.As(context.Background(), &def, build04ObjectOptions).HasError())
	assert.Equal(t, int64(25), def.DaysToKeep.ValueInt64())

	env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	errResp := &resource.ReadResponse{State: build04State(t, s, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: build04State(t, s, &state)}, errResp)
	require.True(t, errResp.Diagnostics.HasError())
	assert.False(t, errResp.State.Raw.IsNull(), "an error other than 404 must not remove the resource")

	env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(nil, build04NotFound())
	goneResp := &resource.ReadResponse{State: build04State(t, s, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: build04State(t, s, &state)}, goneResp)
	require.False(t, goneResp.Diagnostics.HasError())
	assert.True(t, goneResp.State.Raw.IsNull(), "a 404 means the project is gone")
}

func TestBuildSettingsDataSource_ReadsTheSettings(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetBuildSettingsArgs) (*build.BuildSettings, error) {
			require.NotNil(t, args.Project)
			assert.Equal(t, "proj", *args.Project)
			return build04Settings(10, 30), nil
		},
	)
	cfg := buildSettingsDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), DaysToKeepDeletedBuildsBeforeDestroy: types.Int64Null(),
		DefaultRetentionPolicy: types.ObjectNull(buildSettingsPolicyAttrTypes), MaximumRetentionPolicy: types.ObjectNull(buildSettingsPolicyAttrTypes),
	}

	resp := build04DataSourceRead(t, &BuildSettingsDataSource{client: env.client}, &cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildSettingsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "proj", got.ID.ValueString())
	assert.Equal(t, int64(30), got.DaysToKeepDeletedBuildsBeforeDestroy.ValueInt64())
	var def, maxi buildSettingsPolicyModel
	require.False(t, got.DefaultRetentionPolicy.As(context.Background(), &def, build04ObjectOptions).HasError())
	require.False(t, got.MaximumRetentionPolicy.As(context.Background(), &maxi, build04ObjectOptions).HasError())
	assert.Equal(t, int64(10), def.DaysToKeep.ValueInt64())
	assert.Equal(t, int64(30), maxi.DaysToKeep.ValueInt64())
	assert.Equal(t, int64(10), maxi.MinimumToKeep.ValueInt64())
}

func TestBuildSettingsDataSource_ReturnsAnAPIError(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	cfg := buildSettingsDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), DaysToKeepDeletedBuildsBeforeDestroy: types.Int64Null(),
		DefaultRetentionPolicy: types.ObjectNull(buildSettingsPolicyAttrTypes), MaximumRetentionPolicy: types.ObjectNull(buildSettingsPolicyAttrTypes),
	}
	resp := build04DataSourceRead(t, &BuildSettingsDataSource{client: env.client}, &cfg)
	require.True(t, resp.Diagnostics.HasError())
}

func TestBuildSettingsDataSource_NoProjectReadsTheOrganisationSettings(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetBuildSettingsArgs) (*build.BuildSettings, error) {
			assert.Nil(t, args.Project)
			return build04Settings(10, 30), nil
		},
	)
	cfg := buildSettingsDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), DaysToKeepDeletedBuildsBeforeDestroy: types.Int64Null(),
		DefaultRetentionPolicy: types.ObjectNull(buildSettingsPolicyAttrTypes), MaximumRetentionPolicy: types.ObjectNull(buildSettingsPolicyAttrTypes),
	}
	resp := build04DataSourceRead(t, &BuildSettingsDataSource{client: env.client}, &cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildSettingsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, buildSettingsOrganizationID, got.ID.ValueString())
}
