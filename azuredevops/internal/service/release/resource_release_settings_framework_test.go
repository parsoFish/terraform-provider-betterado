//go:build all || release

package release

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasesettings"
)

const releaseSettingsTestProject = "00000000-0000-0000-0000-0000000000a4"

func releaseSettingsTestInt(v int) *int    { return &v }
func releaseSettingsTestBool(v bool) *bool { return &v }

func releaseSettingsTestPolicy(days, releases int, retain bool) *releaseapi.EnvironmentRetentionPolicy {
	return &releaseapi.EnvironmentRetentionPolicy{
		DaysToKeep:     releaseSettingsTestInt(days),
		ReleasesToKeep: releaseSettingsTestInt(releases),
		RetainBuild:    releaseSettingsTestBool(retain),
	}
}

func releaseSettingsTestPolicyObject(days, releases int64, retain bool) types.Object {
	return types.ObjectValueMust(releaseSettingsPolicyAttrTypes, map[string]attr.Value{
		"days_to_keep":     types.Int64Value(days),
		"releases_to_keep": types.Int64Value(releases),
		"retain_build":     types.BoolValue(retain),
	})
}

// releaseSettingsTestModel sets retain_build of the default policy, the one
// value a project can change; every other value is unknown, as Computed values
// are in a plan.
func releaseSettingsTestModel(retain bool) releaseSettingsModel {
	return releaseSettingsModel{
		ID:         types.StringUnknown(),
		ProjectID:  types.StringValue(releaseSettingsTestProject),
		Retention:  releaseSettingsRetentionWithRetainBuild(retain),
		Compliance: types.ObjectUnknown(releaseSettingsComplianceAttrTypes),
	}
}

// releaseSettingsTestNoRetention leaves retention to the plan (unknown, as an
// Optional+Computed attribute is when it is not configured).
func releaseSettingsTestNoRetention() releaseSettingsModel {
	m := releaseSettingsTestModel(true)
	m.Retention = types.ObjectUnknown(releaseSettingsRetentionAttrTypes)
	return m
}

func releaseSettingsTestComplianceValue(t *testing.T, m releaseSettingsModel) bool {
	t.Helper()
	v, ok := m.Compliance.Attributes()["check_for_credentials_and_other_secrets"].(types.Bool)
	require.True(t, ok, "compliance.check_for_credentials_and_other_secrets must be a bool")
	return v.ValueBool()
}

func releaseSettingsTestResource(t *testing.T, c releasesettings.Client) (*releaseSettingsResource, resource.SchemaResponse) {
	t.Helper()
	r := &releaseSettingsResource{client: &client.AggregatedClient{ReleaseSettingsClient: c, Ctx: context.Background()}}
	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "schema: %v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(context.Background()).HasError())
	return r, schemaResp
}

func releaseSettingsTestState(t *testing.T, schemaResp resource.SchemaResponse, m *releaseSettingsModel) tfsdk.State {
	t.Helper()
	state := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, state.Set(context.Background(), m).HasError())
	return state
}

func releaseSettingsTestStored() *releaseapi.ReleaseSettings {
	return &releaseapi.ReleaseSettings{
		RetentionSettings: &releaseapi.RetentionSettings{
			DaysToKeepDeletedReleases:         releaseSettingsTestInt(14),
			DefaultEnvironmentRetentionPolicy: releaseSettingsTestPolicy(30, 3, true),
			MaximumEnvironmentRetentionPolicy: releaseSettingsTestPolicy(365, 25, true),
		},
		ComplianceSettings: &releaseapi.ComplianceSettings{CheckForCredentialsAndOtherSecrets: releaseSettingsTestBool(false)},
	}
}

// releaseSettingsTestInitPrivate gives a response the private state the framework
// would hand a resource. The type is internal to the framework, so it is built by reflection.
func releaseSettingsTestInitPrivate(response any) {
	field := reflect.ValueOf(response).Elem().FieldByName("Private")
	field.Set(reflect.New(field.Type().Elem()))
}

func releaseSettingsTestNotFound() error {
	code := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &code}
}

func TestReleaseSettings_Create_StateFromWriteResponse(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockReleasesettingsClient(ctrl)
	ctx := context.Background()

	// The write must carry the whole stored document with only retain_build
	// changed: the service requires it and answers any other difference with
	// VS402980.
	wantWritten := releaseSettingsTestStored()
	wantWritten.RetentionSettings.DefaultEnvironmentRetentionPolicy.RetainBuild = releaseSettingsTestBool(false)

	// The service answers the write with what it stored. A read issued after the
	// write could still return the old document, so none is expected: the mock
	// fails the test on a second GetReleaseSettings. The answer differs from the
	// request in one value to prove that state is built from it.
	stored := releaseSettingsTestStored()
	stored.RetentionSettings.DefaultEnvironmentRetentionPolicy.RetainBuild = releaseSettingsTestBool(false)
	stored.RetentionSettings.DaysToKeepDeletedReleases = releaseSettingsTestInt(15)

	gomock.InOrder(
		mock.EXPECT().GetReleaseSettings(ctx, gomock.Any()).Return(releaseSettingsTestStored(), nil).Times(1),
		mock.EXPECT().UpdateReleaseSettings(ctx, gomock.Any()).DoAndReturn(
			func(_ context.Context, args releasesettings.UpdateReleaseSettingsArgs) (*releaseapi.ReleaseSettings, error) {
				assert.Equal(t, releaseSettingsTestProject, *args.Project)
				assert.Equal(t, wantWritten, args.ReleaseSettings)
				return stored, nil
			},
		).Times(1),
	)

	r, schemaResp := releaseSettingsTestResource(t, mock)
	m := releaseSettingsTestModel(false)
	req := resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: releaseSettingsTestState(t, schemaResp, &m).Raw}}
	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	releaseSettingsTestInitPrivate(&resp)
	r.Create(ctx, req, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got releaseSettingsModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, releaseSettingsTestProject, got.ID.ValueString())
	var retention releaseSettingsRetentionModel
	require.False(t, got.Retention.As(ctx, &retention, releaseSettingsAsOptions).HasError())
	assert.Equal(t, int64(15), retention.DaysToKeepDeletedReleases.ValueInt64(), "state comes from the write's answer")
	var defaultPolicy releaseSettingsPolicyModel
	require.False(t, retention.DefaultPolicy.As(ctx, &defaultPolicy, releaseSettingsAsOptions).HasError())
	assert.False(t, defaultPolicy.RetainBuild.ValueBool())
	assert.Equal(t, int64(30), defaultPolicy.DaysToKeep.ValueInt64())
	var maxPolicy releaseSettingsPolicyModel
	require.False(t, retention.MaximumPolicy.As(ctx, &maxPolicy, releaseSettingsAsOptions).HasError())
	assert.Equal(t, int64(365), maxPolicy.DaysToKeep.ValueInt64())
	assert.Equal(t, int64(25), maxPolicy.ReleasesToKeep.ValueInt64())
	assert.False(t, releaseSettingsTestComplianceValue(t, got))
}

// A plan that leaves retention unknown writes the stored document back unchanged.
func TestReleaseSettings_Update_KeepsUnsetValuesAsStored(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockReleasesettingsClient(ctrl)
	ctx := context.Background()

	current := releaseSettingsTestStored()
	current.RetentionSettings.DaysToKeepDeletedReleases = releaseSettingsTestInt(21)
	current.RetentionSettings.DefaultEnvironmentRetentionPolicy.RetainBuild = releaseSettingsTestBool(false)
	current.ComplianceSettings.CheckForCredentialsAndOtherSecrets = releaseSettingsTestBool(true)

	mock.EXPECT().GetReleaseSettings(ctx, gomock.Any()).Return(current, nil).Times(1)
	mock.EXPECT().UpdateReleaseSettings(ctx, gomock.Any()).DoAndReturn(
		func(_ context.Context, args releasesettings.UpdateReleaseSettingsArgs) (*releaseapi.ReleaseSettings, error) {
			assert.Equal(t, current, args.ReleaseSettings)
			return args.ReleaseSettings, nil
		},
	).Times(1)

	r, schemaResp := releaseSettingsTestResource(t, mock)
	m := releaseSettingsTestNoRetention()
	req := resource.UpdateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: releaseSettingsTestState(t, schemaResp, &m).Raw}}
	resp := resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Update(ctx, req, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got releaseSettingsModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	var retention releaseSettingsRetentionModel
	require.False(t, got.Retention.As(ctx, &retention, releaseSettingsAsOptions).HasError())
	assert.Equal(t, int64(21), retention.DaysToKeepDeletedReleases.ValueInt64())
	assert.True(t, releaseSettingsTestComplianceValue(t, got))
}

func TestReleaseSettings_Create_ReportsWriteFailure(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockReleasesettingsClient(ctrl)
	ctx := context.Background()
	mock.EXPECT().GetReleaseSettings(ctx, gomock.Any()).Return(releaseSettingsTestStored(), nil)
	mock.EXPECT().UpdateReleaseSettings(ctx, gomock.Any()).Return(nil, errors.New("boom"))

	r, schemaResp := releaseSettingsTestResource(t, mock)
	m := releaseSettingsTestModel(false)
	req := resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: releaseSettingsTestState(t, schemaResp, &m).Raw}}
	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	releaseSettingsTestInitPrivate(&resp)
	r.Create(ctx, req, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestReleaseSettings_Apply_DoesNotMutateCurrent(t *testing.T) {
	current := releaseSettingsTestStored()
	snapshot := releaseSettingsTestStored()
	m := releaseSettingsTestModel(false)
	out, diags := releaseSettingsApply(context.Background(), current, &m)
	require.False(t, diags.HasError())
	assert.Equal(t, snapshot, current, "the stored settings passed in must not change")
	assert.False(t, *out.RetentionSettings.DefaultEnvironmentRetentionPolicy.RetainBuild)
	assert.Equal(t, 30, *out.RetentionSettings.DefaultEnvironmentRetentionPolicy.DaysToKeep)
}

func TestReleaseSettings_Read(t *testing.T) {
	ctx := context.Background()
	prior := releaseSettingsTestModel(false)
	prior.ID = types.StringValue(releaseSettingsTestProject)

	t.Run("stored values replace state", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mock := azdosdkmocks.NewMockReleasesettingsClient(ctrl)
		mock.EXPECT().GetReleaseSettings(ctx, gomock.Any()).Return(releaseSettingsTestStored(), nil)
		r, schemaResp := releaseSettingsTestResource(t, mock)
		resp := resource.ReadResponse{State: releaseSettingsTestState(t, schemaResp, &prior)}
		r.Read(ctx, resource.ReadRequest{State: releaseSettingsTestState(t, schemaResp, &prior)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got releaseSettingsModel
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.False(t, releaseSettingsTestComplianceValue(t, got))
		var retention releaseSettingsRetentionModel
		require.False(t, got.Retention.As(ctx, &retention, releaseSettingsAsOptions).HasError())
		var defaultPolicy releaseSettingsPolicyModel
		require.False(t, retention.DefaultPolicy.As(ctx, &defaultPolicy, releaseSettingsAsOptions).HasError())
		assert.True(t, defaultPolicy.RetainBuild.ValueBool(), "the stored value replaces the state's false")
	})
	t.Run("404 removes the resource", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mock := azdosdkmocks.NewMockReleasesettingsClient(ctrl)
		mock.EXPECT().GetReleaseSettings(ctx, gomock.Any()).Return(nil, releaseSettingsTestNotFound())
		r, schemaResp := releaseSettingsTestResource(t, mock)
		resp := resource.ReadResponse{State: releaseSettingsTestState(t, schemaResp, &prior)}
		r.Read(ctx, resource.ReadRequest{State: releaseSettingsTestState(t, schemaResp, &prior)}, &resp)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull(), "state must be removed")
	})
	t.Run("other errors are returned", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mock := azdosdkmocks.NewMockReleasesettingsClient(ctrl)
		mock.EXPECT().GetReleaseSettings(ctx, gomock.Any()).Return(nil, errors.New("service unavailable"))
		r, schemaResp := releaseSettingsTestResource(t, mock)
		resp := resource.ReadResponse{State: releaseSettingsTestState(t, schemaResp, &prior)}
		r.Read(ctx, resource.ReadRequest{State: releaseSettingsTestState(t, schemaResp, &prior)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull(), "state must be kept")
	})
}

// Delete puts back the retain_build recorded when the settings were adopted and
// reads it back. The cases drive restore with a record, as Delete does with the
// private state of a resource that was created (not imported).
func TestReleaseSettings_Delete(t *testing.T) {
	ctx := context.Background()

	// A project whose retain_build was changed from true to false by the resource.
	changed := releaseSettingsTestStored()
	changed.RetentionSettings.DefaultEnvironmentRetentionPolicy.RetainBuild = releaseSettingsTestBool(false)

	cases := map[string]struct {
		getErr  error
		putErr  error
		wantPut bool
		wantErr bool
	}{
		"restores the recorded value": {wantPut: true},
		"project already gone":        {getErr: releaseSettingsTestNotFound()},
		"gone while restoring":        {putErr: releaseSettingsTestNotFound(), wantPut: true},
		"read failure":                {getErr: errors.New("unavailable"), wantErr: true},
		"write failure":               {putErr: errors.New("denied"), wantPut: true, wantErr: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()
			mock := azdosdkmocks.NewMockReleasesettingsClient(ctrl)
			if tc.getErr != nil {
				mock.EXPECT().GetReleaseSettings(ctx, gomock.Any()).Return(nil, tc.getErr)
			} else {
				// The first read feeds the write; the second is the read-back.
				mock.EXPECT().GetReleaseSettings(ctx, gomock.Any()).Return(changed, nil)
			}
			if tc.wantPut {
				mock.EXPECT().UpdateReleaseSettings(ctx, gomock.Any()).DoAndReturn(
					func(_ context.Context, args releasesettings.UpdateReleaseSettingsArgs) (*releaseapi.ReleaseSettings, error) {
						assert.Equal(t, releaseSettingsTestProject, *args.Project)
						assert.Equal(t, releaseSettingsTestStored(), args.ReleaseSettings)
						return nil, tc.putErr
					},
				)
				if tc.putErr == nil {
					mock.EXPECT().GetReleaseSettings(ctx, gomock.Any()).Return(releaseSettingsTestStored(), nil)
				}
			}
			r, _ := releaseSettingsTestResource(t, mock)
			store := releaseOrgPipelineSettingsFakePrivate{}
			require.False(t, adoption.Record(ctx, store, releaseSettingsPriorKey, releaseSettingsPrior{RetainBuild: releaseSettingsTestBool(true)}).HasError())
			diags := r.restore(ctx, releaseSettingsTestProject, store)
			assert.Equal(t, tc.wantErr, diags.HasError(), "%v", diags)
			if name == "write failure" {
				assert.Contains(t, diags.Errors()[0].Detail(), "denied")
			}
		})
	}
}

// A value the service does not show after the restore is an error naming what
// could not be put back.
func TestReleaseSettings_Delete_ReportsAValueTheServiceKeeps(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockReleasesettingsClient(ctrl)
	changed := releaseSettingsTestStored()
	changed.RetentionSettings.DefaultEnvironmentRetentionPolicy.RetainBuild = releaseSettingsTestBool(false)
	mock.EXPECT().GetReleaseSettings(ctx, gomock.Any()).Return(changed, nil).AnyTimes()
	mock.EXPECT().UpdateReleaseSettings(ctx, gomock.Any()).Return(nil, nil)

	r, _ := releaseSettingsTestResource(t, mock)
	r.restoreTimeout = 20 * time.Millisecond
	store := releaseOrgPipelineSettingsFakePrivate{}
	require.False(t, adoption.Record(ctx, store, releaseSettingsPriorKey, releaseSettingsPrior{RetainBuild: releaseSettingsTestBool(true)}).HasError())
	diags := r.restore(ctx, releaseSettingsTestProject, store)
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), `"retain_build":true`)
}

// A project whose service held no retain_build when the settings were adopted
// cannot have one removed again: destroy succeeds with a warning that names it.
func TestReleaseSettings_Delete_APriorWithoutAValueWarnsAndSucceeds(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockReleasesettingsClient(ctrl) // any call fails the test
	r, _ := releaseSettingsTestResource(t, mock)
	store := releaseOrgPipelineSettingsFakePrivate{}
	require.False(t, adoption.Record(ctx, store, releaseSettingsPriorKey, releaseSettingsPrior{}).HasError())
	diags := r.restore(ctx, releaseSettingsTestProject, store)
	require.False(t, diags.HasError(), "%v", diags)
	require.Len(t, diags.Warnings(), 1)
	assert.Contains(t, diags.Warnings()[0].Detail(), "retain_build")
}

// An imported resource has no record: Delete leaves the settings as they are.
func TestReleaseSettings_Delete_ImportedLeavesTheSettings(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockReleasesettingsClient(ctrl) // any call fails the test
	r, schemaResp := releaseSettingsTestResource(t, mock)
	prior := releaseSettingsTestModel(false)
	prior.ID = types.StringValue(releaseSettingsTestProject)
	resp := resource.DeleteResponse{State: releaseSettingsTestState(t, schemaResp, &prior)}
	r.Delete(context.Background(), resource.DeleteRequest{State: releaseSettingsTestState(t, schemaResp, &prior)}, &resp)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

// Create records retain_build as the project had it, and keeps state with the
// record when the step after the write fails (here: the service answers no settings).
func TestReleaseSettings_Create_RecordsPriorAndKeepsStateWhenAfterWriteFails(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockReleasesettingsClient(ctrl)
	mock.EXPECT().GetReleaseSettings(ctx, gomock.Any()).Return(releaseSettingsTestStored(), nil).Times(1)
	mock.EXPECT().UpdateReleaseSettings(ctx, gomock.Any()).Return(nil, nil)

	r, schemaResp := releaseSettingsTestResource(t, mock)
	m := releaseSettingsTestModel(false)
	store := releaseOrgPipelineSettingsFakePrivate{}
	state := tfsdk.State{Schema: schemaResp.Schema}
	diags := r.create(ctx, &m, store, &state)
	require.True(t, diags.HasError())
	assert.False(t, state.Raw.IsNull(), "state must be saved so the record is kept")
	assert.True(t, state.Raw.IsFullyKnown(), "no unknown value may be saved")
	prior, found, d := adoption.Recorded[releaseSettingsPrior](ctx, store, releaseSettingsPriorKey)
	require.False(t, d.HasError())
	require.True(t, found)
	require.NotNil(t, prior.RetainBuild)
	assert.True(t, *prior.RetainBuild, "the value the project had before the write")
}

func TestReleaseSettings_ImportState(t *testing.T) {
	r, schemaResp := releaseSettingsTestResource(t, nil)
	ctx := context.Background()

	empty := releaseSettingsModel{
		ID: types.StringNull(), ProjectID: types.StringNull(),
		Retention:  types.ObjectNull(releaseSettingsRetentionAttrTypes),
		Compliance: types.ObjectNull(releaseSettingsComplianceAttrTypes),
	}
	resp := resource.ImportStateResponse{State: releaseSettingsTestState(t, schemaResp, &empty)}
	r.ImportState(ctx, resource.ImportStateRequest{ID: releaseSettingsTestProject}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got releaseSettingsModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, releaseSettingsTestProject, got.ProjectID.ValueString())
	assert.Equal(t, releaseSettingsTestProject, got.ID.ValueString())

	bad := resource.ImportStateResponse{State: releaseSettingsTestState(t, schemaResp, &empty)}
	r.ImportState(ctx, resource.ImportStateRequest{ID: ""}, &bad)
	assert.True(t, bad.Diagnostics.HasError())
}

func TestReleaseSettingsDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockReleasesettingsClient(ctrl)
	ctx := context.Background()
	mock.EXPECT().GetReleaseSettings(ctx, gomock.Any()).Return(releaseSettingsTestStored(), nil)

	d := &releaseSettingsDataSource{client: &client.AggregatedClient{ReleaseSettingsClient: mock, Ctx: ctx}}
	var schemaResp datasource.SchemaResponse
	d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError())

	cfg := releaseSettingsModel{
		ID: types.StringNull(), ProjectID: types.StringValue(releaseSettingsTestProject),
		Retention:  types.ObjectNull(releaseSettingsRetentionAttrTypes),
		Compliance: types.ObjectNull(releaseSettingsComplianceAttrTypes),
	}
	cfgState := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, cfgState.Set(ctx, &cfg).HasError())
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: cfgState.Raw}}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got releaseSettingsModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, releaseSettingsTestProject, got.ID.ValueString())
	var retention releaseSettingsRetentionModel
	require.False(t, got.Retention.As(ctx, &retention, releaseSettingsAsOptions).HasError())
	assert.Equal(t, int64(14), retention.DaysToKeepDeletedReleases.ValueInt64())
}
