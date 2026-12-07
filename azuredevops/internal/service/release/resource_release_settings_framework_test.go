//go:build all || release

package release

import (
	"context"
	"errors"
	"net/http"
	"testing"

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

// releaseSettingsTestFullModel configures every attribute.
func releaseSettingsTestFullModel() releaseSettingsModel {
	return releaseSettingsModel{
		ID:        types.StringUnknown(),
		ProjectID: types.StringValue(releaseSettingsTestProject),
		Retention: types.ObjectValueMust(releaseSettingsRetentionAttrTypes, map[string]attr.Value{
			"days_to_keep_deleted_releases":        types.Int64Value(7),
			"default_environment_retention_policy": releaseSettingsTestPolicyObject(20, 5, false),
			"maximum_environment_retention_policy": releaseSettingsTestPolicyObject(300, 20, false),
		}),
		Compliance: types.ObjectValueMust(releaseSettingsComplianceAttrTypes, map[string]attr.Value{
			"check_for_credentials_and_other_secrets": types.BoolValue(true),
		}),
	}
}

// releaseSettingsTestOnlyCompliance configures compliance and leaves retention
// to the plan (unknown, as Optional+Computed attributes are when not set).
func releaseSettingsTestOnlyCompliance() releaseSettingsModel {
	m := releaseSettingsTestFullModel()
	m.Retention = types.ObjectUnknown(releaseSettingsRetentionAttrTypes)
	return m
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

func releaseSettingsTestNotFound() error {
	code := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &code}
}

func TestReleaseSettings_Create_StateFromWriteResponse(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockReleasesettingsClient(ctrl)
	ctx := context.Background()

	// The service answers the write with what it stored. A read issued after
	// the write could still return the old document, so none is expected: the
	// mock fails the test on a second GetReleaseSettings.
	stored := releaseSettingsTestStored()
	stored.RetentionSettings.DaysToKeepDeletedReleases = releaseSettingsTestInt(7)
	stored.RetentionSettings.DefaultEnvironmentRetentionPolicy = releaseSettingsTestPolicy(20, 5, false)
	stored.RetentionSettings.MaximumEnvironmentRetentionPolicy = releaseSettingsTestPolicy(300, 20, false)
	stored.ComplianceSettings.CheckForCredentialsAndOtherSecrets = releaseSettingsTestBool(true)

	gomock.InOrder(
		mock.EXPECT().GetReleaseSettings(ctx, gomock.Any()).Return(releaseSettingsTestStored(), nil).Times(1),
		mock.EXPECT().UpdateReleaseSettings(ctx, gomock.Any()).DoAndReturn(
			func(_ context.Context, args releasesettings.UpdateReleaseSettingsArgs) (*releaseapi.ReleaseSettings, error) {
				assert.Equal(t, releaseSettingsTestProject, *args.Project)
				assert.Equal(t, stored, args.ReleaseSettings)
				return stored, nil
			}).Times(1),
	)

	r, schemaResp := releaseSettingsTestResource(t, mock)
	full := releaseSettingsTestFullModel()
	req := resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: releaseSettingsTestState(t, schemaResp, &full).Raw}}
	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Create(ctx, req, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got releaseSettingsModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, releaseSettingsTestProject, got.ID.ValueString())
	var retention releaseSettingsRetentionModel
	require.False(t, got.Retention.As(ctx, &retention, releaseSettingsAsOptions).HasError())
	assert.Equal(t, int64(7), retention.DaysToKeepDeletedReleases.ValueInt64())
	var maxPolicy releaseSettingsPolicyModel
	require.False(t, retention.MaximumPolicy.As(ctx, &maxPolicy, releaseSettingsAsOptions).HasError())
	assert.Equal(t, int64(300), maxPolicy.DaysToKeep.ValueInt64())
	assert.Equal(t, int64(20), maxPolicy.ReleasesToKeep.ValueInt64())
	assert.False(t, maxPolicy.RetainBuild.ValueBool())
	var compliance releaseSettingsComplianceModel
	require.False(t, got.Compliance.As(ctx, &compliance, releaseSettingsAsOptions).HasError())
	assert.True(t, compliance.CheckForCredentialsAndOtherSecrets.ValueBool())
}

// A plan that leaves retention unknown writes the stored retention back
// unchanged, so setting one section never resets the other.
func TestReleaseSettings_Update_KeepsUnsetSectionsAsStored(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockReleasesettingsClient(ctrl)
	ctx := context.Background()

	current := releaseSettingsTestStored()
	current.RetentionSettings.DaysToKeepDeletedReleases = releaseSettingsTestInt(21)
	want := releaseSettingsTestStored()
	want.RetentionSettings.DaysToKeepDeletedReleases = releaseSettingsTestInt(21)
	want.ComplianceSettings.CheckForCredentialsAndOtherSecrets = releaseSettingsTestBool(true)

	mock.EXPECT().GetReleaseSettings(ctx, gomock.Any()).Return(current, nil).Times(1)
	mock.EXPECT().UpdateReleaseSettings(ctx, gomock.Any()).DoAndReturn(
		func(_ context.Context, args releasesettings.UpdateReleaseSettingsArgs) (*releaseapi.ReleaseSettings, error) {
			assert.Equal(t, want, args.ReleaseSettings)
			return args.ReleaseSettings, nil
		}).Times(1)

	r, schemaResp := releaseSettingsTestResource(t, mock)
	only := releaseSettingsTestOnlyCompliance()
	req := resource.UpdateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: releaseSettingsTestState(t, schemaResp, &only).Raw}}
	resp := resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Update(ctx, req, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got releaseSettingsModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	var retention releaseSettingsRetentionModel
	require.False(t, got.Retention.As(ctx, &retention, releaseSettingsAsOptions).HasError())
	assert.Equal(t, int64(21), retention.DaysToKeepDeletedReleases.ValueInt64())
}

func TestReleaseSettings_Create_ReportsWriteFailure(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockReleasesettingsClient(ctrl)
	ctx := context.Background()
	mock.EXPECT().GetReleaseSettings(ctx, gomock.Any()).Return(releaseSettingsTestStored(), nil)
	mock.EXPECT().UpdateReleaseSettings(ctx, gomock.Any()).Return(nil, errors.New("boom"))

	r, schemaResp := releaseSettingsTestResource(t, mock)
	full := releaseSettingsTestFullModel()
	req := resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: releaseSettingsTestState(t, schemaResp, &full).Raw}}
	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Create(ctx, req, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestReleaseSettings_Apply_DoesNotMutateCurrent(t *testing.T) {
	current := releaseSettingsTestStored()
	snapshot := releaseSettingsTestStored()
	full := releaseSettingsTestFullModel()
	out, diags := releaseSettingsApply(context.Background(), current, &full)
	require.False(t, diags.HasError())
	assert.Equal(t, snapshot, current, "the stored settings passed in must not change")
	assert.Equal(t, 300, *out.RetentionSettings.MaximumEnvironmentRetentionPolicy.DaysToKeep)
}

func TestReleaseSettings_Read(t *testing.T) {
	ctx := context.Background()
	prior := releaseSettingsTestFullModel()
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
		var compliance releaseSettingsComplianceModel
		require.False(t, got.Compliance.As(ctx, &compliance, releaseSettingsAsOptions).HasError())
		assert.False(t, compliance.CheckForCredentialsAndOtherSecrets.ValueBool())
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

func TestReleaseSettings_Delete(t *testing.T) {
	ctx := context.Background()
	prior := releaseSettingsTestFullModel()
	prior.ID = types.StringValue(releaseSettingsTestProject)

	cases := map[string]struct {
		err     error
		wantErr bool
	}{
		"restores the defaults": {},
		"project already gone":  {err: releaseSettingsTestNotFound()},
		"other failure":         {err: errors.New("denied"), wantErr: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()
			mock := azdosdkmocks.NewMockReleasesettingsClient(ctrl)
			mock.EXPECT().UpdateReleaseSettings(ctx, gomock.Any()).DoAndReturn(
				func(_ context.Context, args releasesettings.UpdateReleaseSettingsArgs) (*releaseapi.ReleaseSettings, error) {
					assert.Equal(t, releaseSettingsTestProject, *args.Project)
					assert.Equal(t, releaseSettingsTestStored(), args.ReleaseSettings)
					return nil, tc.err
				})
			r, schemaResp := releaseSettingsTestResource(t, mock)
			resp := resource.DeleteResponse{State: releaseSettingsTestState(t, schemaResp, &prior)}
			r.Delete(ctx, resource.DeleteRequest{State: releaseSettingsTestState(t, schemaResp, &prior)}, &resp)
			assert.Equal(t, tc.wantErr, resp.Diagnostics.HasError())
		})
	}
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
