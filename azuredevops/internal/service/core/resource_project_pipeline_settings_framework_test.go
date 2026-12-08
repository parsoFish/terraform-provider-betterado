//go:build all || core

package core

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const projectPipelineSettingsTestProject = "11111111-1111-1111-1111-111111111111"

func projectPipelineSettingsTestResource(t *testing.T) (*ProjectPipelineSettingsResource, *azdosdkmocks.MockBuildClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockBuildClient(ctrl)
	agg := &client.AggregatedClient{BuildClient: mock, Ctx: context.Background()}
	return &ProjectPipelineSettingsResource{client: agg}, mock
}

func projectPipelineSettingsTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewProjectPipelineSettingsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func projectPipelineSettingsNullRaw(t *testing.T) tftypes.Value {
	t.Helper()
	return tftypes.NewValue(projectPipelineSettingsTestSchema(t).Type().TerraformType(context.Background()), nil)
}

// projectPipelineSettingsRawOf renders a model as a raw value; every attribute the
// model leaves at its zero value is null.
func projectPipelineSettingsRawOf(t *testing.T, m projectPipelineSettingsModel) tftypes.Value {
	t.Helper()
	s := projectPipelineSettingsTestSchema(t)
	plan := tfsdk.Plan{Schema: s, Raw: projectPipelineSettingsNullRaw(t)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

// projectPipelineSettingsFakePrivate is an in-memory private state.
type projectPipelineSettingsFakePrivate map[string][]byte

func (p projectPipelineSettingsFakePrivate) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return p[key], nil
}

func (p projectPipelineSettingsFakePrivate) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	p[key] = value
	return nil
}

// projectPipelineSettingsUnknownPlan is the plan of a create whose config sets only the
// project: every optional+computed boolean is unknown.
func projectPipelineSettingsUnknownPlan() projectPipelineSettingsModel {
	m := projectPipelineSettingsModel{ID: types.StringUnknown(), ProjectID: types.StringValue(projectPipelineSettingsTestProject)}
	for _, f := range projectPipelineSettingsFields {
		*f.model(&m) = types.BoolUnknown()
	}
	return m
}

func projectPipelineSettingsAllUnknownCount(m projectPipelineSettingsModel) int {
	n := 0
	for _, f := range projectPipelineSettingsFields {
		if f.model(&m).IsUnknown() {
			n++
		}
	}
	return n
}

// projectPipelineSettingsServed returns settings with every field set to v.
func projectPipelineSettingsServed(v bool) *build.PipelineGeneralSettings {
	s := &build.PipelineGeneralSettings{}
	for _, f := range projectPipelineSettingsFields {
		b := v
		*f.api(s) = &b
	}
	return s
}

func projectPipelineSettingsFastSettle(t *testing.T) {
	t.Helper()
	timeout, interval := projectPipelineSettingsSettleTimeout, projectPipelineSettingsSettleInterval
	projectPipelineSettingsSettleTimeout, projectPipelineSettingsSettleInterval = 50*time.Millisecond, time.Millisecond
	t.Cleanup(func() {
		projectPipelineSettingsSettleTimeout, projectPipelineSettingsSettleInterval = timeout, interval
	})
}

// core-060: an omitted boolean is unknown in the plan; Create must resolve it from the
// service, never leave it unknown (Terraform rejects the apply).
func TestProjectPipelineSettings_Create_ResolvesOmittedBooleans(t *testing.T) {
	projectPipelineSettingsFastSettle(t)
	r, mock := projectPipelineSettingsTestResource(t)

	// The original values, the PATCH, then the read that reflects it.
	mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(projectPipelineSettingsServed(true), nil)
	var sent *build.PipelineGeneralSettings
	mock.EXPECT().UpdateBuildGeneralSettings(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a build.UpdateBuildGeneralSettingsArgs) (*build.PipelineGeneralSettings, error) {
			sent = a.NewSettings
			return nil, nil
		})
	after := projectPipelineSettingsServed(false)
	after.PublishPipelineMetadata = converter.Bool(true)
	mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(after, nil).Times(projectPipelineSettingsSettleReads)

	got := projectPipelineSettingsUnknownPlan()
	got.PublishPipelineMetadata = types.BoolValue(true)
	diags, wrote := r.createSettings(context.Background(), &got, projectPipelineSettingsFakePrivate{})
	require.False(t, diags.HasError(), "%v", diags)
	assert.True(t, wrote)

	require.NotNil(t, sent)
	require.NotNil(t, sent.PublishPipelineMetadata)
	assert.True(t, *sent.PublishPipelineMetadata)
	assert.Nil(t, sent.StatusBadgesArePrivate, "an omitted boolean is not sent")

	assert.Equal(t, projectPipelineSettingsTestProject, got.ID.ValueString())
	assert.Zero(t, projectPipelineSettingsAllUnknownCount(got), "no attribute may stay unknown after apply")
	assert.True(t, got.PublishPipelineMetadata.ValueBool(), "a configured value is the planned one")
	assert.False(t, got.StatusBadgesArePrivate.ValueBool(), "an omitted value comes from the service")
}

// The service lags behind a write: the first reads still return the old value. Create
// polls until the write shows, and never builds state from the stale read.
func TestProjectPipelineSettings_Create_WaitsForAStaleRead(t *testing.T) {
	projectPipelineSettingsFastSettle(t)
	r, mock := projectPipelineSettingsTestResource(t)

	stale := projectPipelineSettingsServed(false)
	fresh := projectPipelineSettingsServed(false)
	fresh.BuildsEnabledForForks = converter.Bool(true)
	gomock.InOrder(
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(stale, nil), // the original
		mock.EXPECT().UpdateBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, nil),
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(stale, nil),
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(stale, nil),
		// the first fresh read is followed by a stale one: the service flips for a moment
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(fresh, nil),
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(stale, nil),
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(fresh, nil).Times(projectPipelineSettingsSettleReads),
	)

	got := projectPipelineSettingsUnknownPlan()
	got.BuildsEnabledForForks = types.BoolValue(true)
	diags, wrote := r.createSettings(context.Background(), &got, projectPipelineSettingsFakePrivate{})
	require.False(t, diags.HasError(), "%v", diags)
	assert.True(t, wrote)
	assert.True(t, got.BuildsEnabledForForks.ValueBool())
	assert.Zero(t, projectPipelineSettingsAllUnknownCount(got))
}

// A setting the service never applies (an organization policy pins it) is an error
// naming it, and the resource is still stored with what the service holds.
func TestProjectPipelineSettings_Create_UnappliedSettingTimesOut(t *testing.T) {
	projectPipelineSettingsFastSettle(t)
	r, mock := projectPipelineSettingsTestResource(t)

	pinned := projectPipelineSettingsServed(false)
	mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(pinned, nil).AnyTimes()
	mock.EXPECT().UpdateBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, nil)

	got := projectPipelineSettingsUnknownPlan()
	got.EnforceJobScope = types.BoolValue(true)
	diags, wrote := r.createSettings(context.Background(), &got, projectPipelineSettingsFakePrivate{})
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "enforce_job_scope")
	assert.True(t, wrote, "the settings were written: the resource must be tracked so a destroy restores them")
	assert.False(t, got.EnforceJobScope.ValueBool(), "the state holds what the service reports")
	assert.Zero(t, projectPipelineSettingsAllUnknownCount(got))
}

func TestProjectPipelineSettings_Create_ErrorsBeforeTheWriteStoreNothing(t *testing.T) {
	r, mock := projectPipelineSettingsTestResource(t)
	mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	got := projectPipelineSettingsUnknownPlan()
	diags, wrote := r.createSettings(context.Background(), &got, projectPipelineSettingsFakePrivate{})
	assert.True(t, diags.HasError())
	assert.False(t, wrote)
}

func TestProjectPipelineSettings_Create_FailedWriteStoresNothing(t *testing.T) {
	r, mock := projectPipelineSettingsTestResource(t)
	mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(projectPipelineSettingsServed(false), nil)
	mock.EXPECT().UpdateBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
	got := projectPipelineSettingsUnknownPlan()
	diags, wrote := r.createSettings(context.Background(), &got, projectPipelineSettingsFakePrivate{})
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "denied")
	assert.False(t, wrote)
}

// A setting the service does not report (the audit flag is absent from the live
// payload) resolves to null, never to unknown.
func TestProjectPipelineSettings_Create_UnreportedSettingIsNull(t *testing.T) {
	projectPipelineSettingsFastSettle(t)
	r, mock := projectPipelineSettingsTestResource(t)

	served := projectPipelineSettingsServed(true)
	served.AuditEnforceSettableVar = nil
	mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(served, nil).Times(2) // the original, then one read: nothing was sent to wait for
	mock.EXPECT().UpdateBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, nil)

	got := projectPipelineSettingsUnknownPlan()
	diags, _ := r.createSettings(context.Background(), &got, projectPipelineSettingsFakePrivate{})
	require.False(t, diags.HasError(), "%v", diags)
	assert.Zero(t, projectPipelineSettingsAllUnknownCount(got))
	assert.True(t, got.AuditEnforceSettableVar.IsNull())
	assert.True(t, got.BuildsEnabledForForks.ValueBool())
}

// Create records the original settings in private state; Delete restores them.
func TestProjectPipelineSettings_Delete_RestoresOriginalSettings(t *testing.T) {
	r, mock := projectPipelineSettingsTestResource(t)

	original := projectPipelineSettingsServed(false)
	managed := projectPipelineSettingsServed(false)
	managed.BuildsEnabledForForks = converter.Bool(true)
	gomock.InOrder(
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(original, nil),
		mock.EXPECT().UpdateBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, nil),
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(managed, nil).Times(projectPipelineSettingsSettleReads),
	)

	plan := projectPipelineSettingsUnknownPlan()
	plan.BuildsEnabledForForks = types.BoolValue(true)
	private := projectPipelineSettingsFakePrivate{}
	diags, _ := r.createSettings(context.Background(), &plan, private)
	require.False(t, diags.HasError(), "%v", diags)
	require.NotEmpty(t, private[projectPipelineSettingsOriginalKey], "Create must record the original settings")

	// The project now holds the managed values, except the one setting somebody else changed.
	current := projectPipelineSettingsServed(true)
	mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(current, nil)
	var restored *build.PipelineGeneralSettings
	mock.EXPECT().UpdateBuildGeneralSettings(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a build.UpdateBuildGeneralSettingsArgs) (*build.PipelineGeneralSettings, error) {
			restored = a.NewSettings
			return original, nil
		})

	require.False(t, r.restoreSettings(context.Background(), projectPipelineSettingsTestProject, private).HasError())

	require.NotNil(t, restored, "Delete must PATCH the original values back")
	for _, f := range projectPipelineSettingsFields {
		got := *f.api(restored)
		if f.readOnly {
			assert.Nil(t, got, "%s cannot be changed, so it is never written", f.name)
			continue
		}
		require.NotNil(t, got, f.name)
		assert.False(t, *got, "%s is restored to its original value", f.name)
	}
}

func TestProjectPipelineSettings_Delete_LeavesSettingsAloneWithoutRecord(t *testing.T) {
	r, _ := projectPipelineSettingsTestResource(t)
	// no API call is expected: the mock fails the test on any
	diags := r.restoreSettings(context.Background(), projectPipelineSettingsTestProject, projectPipelineSettingsFakePrivate{})
	assert.False(t, diags.HasError())
	assert.Len(t, diags.Warnings(), 1, "destroy without a record says the settings stay as Terraform last wrote them")
}

func TestProjectPipelineSettings_Delete_OnlyChangedSettingsAreRestored(t *testing.T) {
	original := projectPipelineSettingsServed(false)
	current := projectPipelineSettingsServed(false)
	on := true
	current.BuildsEnabledForForks = &on

	body := projectPipelineSettingsDiff(original, current)
	require.NotNil(t, body.BuildsEnabledForForks)
	assert.False(t, *body.BuildsEnabledForForks)
	body.BuildsEnabledForForks = nil
	assert.True(t, projectPipelineSettingsIsEmpty(body), "an unchanged setting is not written")

	assert.True(t, projectPipelineSettingsIsEmpty(projectPipelineSettingsDiff(original, original)))
	// a field the service did not report originally cannot be restored
	original.AuditEnforceSettableVar = nil
	current.AuditEnforceSettableVar = &on
	assert.Nil(t, projectPipelineSettingsDiff(original, current).AuditEnforceSettableVar)
}

func TestProjectPipelineSettings_Delete_ErrorsAreReturned(t *testing.T) {
	r, mock := projectPipelineSettingsTestResource(t)

	private := projectPipelineSettingsFakePrivate{}
	encoded, err := json.Marshal(projectPipelineSettingsServed(false))
	require.NoError(t, err)
	require.False(t, private.SetKey(context.Background(), projectPipelineSettingsOriginalKey, encoded).HasError())

	t.Run("a gone project is not an error", func(t *testing.T) {
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
		assert.False(t, r.restoreSettings(context.Background(), projectPipelineSettingsTestProject, private).HasError())
	})
	t.Run("another read error is returned", func(t *testing.T) {
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		assert.True(t, r.restoreSettings(context.Background(), projectPipelineSettingsTestProject, private).HasError())
	})
	t.Run("a failed restore is returned", func(t *testing.T) {
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(projectPipelineSettingsServed(true), nil)
		mock.EXPECT().UpdateBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
		diags := r.restoreSettings(context.Background(), projectPipelineSettingsTestProject, private)
		require.True(t, diags.HasError())
		assert.Contains(t, diags.Errors()[0].Detail(), "denied")
	})
	t.Run("a corrupt record is an error", func(t *testing.T) {
		bad := projectPipelineSettingsFakePrivate{projectPipelineSettingsOriginalKey: []byte("{")}
		assert.True(t, r.restoreSettings(context.Background(), projectPipelineSettingsTestProject, bad).HasError())
	})
}

// An update whose read-back lags behind (the service is eventually consistent) waits for
// the write to show.
func TestProjectPipelineSettings_Update_WaitsForAStaleRead(t *testing.T) {
	projectPipelineSettingsFastSettle(t)
	r, mock := projectPipelineSettingsTestResource(t)
	s := projectPipelineSettingsTestSchema(t)

	mock.EXPECT().UpdateBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, nil)
	// the first reads after the write are stale
	now := projectPipelineSettingsServed(false)
	now.DisableClassicPipelineCreation = converter.Bool(true)
	gomock.InOrder(
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(projectPipelineSettingsServed(false), nil),
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(now, nil).Times(projectPipelineSettingsSettleReads),
	)

	stateModel := projectPipelineSettingsUnknownPlan()
	stateModel.ID = types.StringValue(projectPipelineSettingsTestProject)
	plan := stateModel
	for _, f := range projectPipelineSettingsFields {
		*f.model(&stateModel) = types.BoolValue(false)
		*f.model(&plan) = types.BoolValue(false)
	}
	plan.DisableClassicPipelineCreation = types.BoolValue(true)

	req := resource.UpdateRequest{
		State: tfsdk.State{Schema: s, Raw: projectPipelineSettingsRawOf(t, stateModel)},
		Plan:  tfsdk.Plan{Schema: s, Raw: projectPipelineSettingsRawOf(t, plan)},
	}
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: projectPipelineSettingsRawOf(t, stateModel)}}
	r.Update(context.Background(), req, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got projectPipelineSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.DisableClassicPipelineCreation.ValueBool())
}

func TestProjectPipelineSettings_Read(t *testing.T) {
	s := projectPipelineSettingsTestSchema(t)
	stateModel := projectPipelineSettingsModel{ID: types.StringValue(projectPipelineSettingsTestProject), ProjectID: types.StringValue(projectPipelineSettingsTestProject)}
	for _, f := range projectPipelineSettingsFields {
		*f.model(&stateModel) = types.BoolValue(false)
	}
	readReq := func() resource.ReadRequest {
		return resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: projectPipelineSettingsRawOf(t, stateModel)}}
	}
	readResp := func() *resource.ReadResponse {
		return &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: projectPipelineSettingsRawOf(t, stateModel)}}
	}

	t.Run("every setting comes from the service", func(t *testing.T) {
		r, mock := projectPipelineSettingsTestResource(t)
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(projectPipelineSettingsServed(true), nil)
		resp := readResp()
		r.Read(context.Background(), readReq(), resp)
		require.False(t, resp.Diagnostics.HasError())
		var got projectPipelineSettingsModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		for _, f := range projectPipelineSettingsFields {
			assert.True(t, f.model(&got).ValueBool(), f.name)
		}
	})
	t.Run("a 404 removes the resource", func(t *testing.T) {
		r, mock := projectPipelineSettingsTestResource(t)
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
		resp := readResp()
		r.Read(context.Background(), readReq(), resp)
		assert.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("another error is returned, not treated as gone", func(t *testing.T) {
		r, mock := projectPipelineSettingsTestResource(t)
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp := readResp()
		r.Read(context.Background(), readReq(), resp)
		assert.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestProjectPipelineSettings_Schema(t *testing.T) {
	attrs := projectPipelineSettingsTestSchema(t).Attributes
	for _, f := range projectPipelineSettingsFields {
		a, ok := attrs[f.name]
		require.Truef(t, ok, "%s must be an attribute", f.name)
		assert.True(t, a.IsComputed(), f.name)
		assert.Equal(t, !f.readOnly, a.IsOptional(), f.name)
	}
	assert.Len(t, projectPipelineSettingsFields, 25)
}

func TestProjectPipelineSettings_Expand_SendsOnlyConfiguredValues(t *testing.T) {
	m := projectPipelineSettingsUnknownPlan()
	m.BuildsEnabledForForks = types.BoolValue(true)
	m.DisableImpliedYamlCiTrigger = types.BoolValue(false)
	m.AuditEnforceSettableVar = types.BoolNull()
	m.AllowProjectsToEnablePipelineFailureAnalysis = types.BoolValue(true)

	body := projectPipelineSettingsExpand(&m)
	assert.Nil(t, body.AllowProjectsToEnablePipelineFailureAnalysis, "a read-only setting is never sent")
	require.NotNil(t, body.BuildsEnabledForForks)
	assert.True(t, *body.BuildsEnabledForForks)
	require.NotNil(t, body.DisableImpliedYAMLCiTrigger)
	assert.False(t, *body.DisableImpliedYAMLCiTrigger, "false is a value, not an omission")
	assert.Nil(t, body.AuditEnforceSettableVar)
	assert.Nil(t, body.EnableShellTasksArgsSanitizing)
}

func TestProjectPipelineSettings_Import(t *testing.T) {
	r, mock := projectPipelineSettingsTestResource(t)
	s := projectPipelineSettingsTestSchema(t)
	served := projectPipelineSettingsServed(true)
	served.AuditEnforceSettableVar = nil
	mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(served, nil)

	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: projectPipelineSettingsNullRaw(t)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: projectPipelineSettingsTestProject}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got projectPipelineSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, projectPipelineSettingsTestProject, got.ProjectID.ValueString())
	assert.True(t, got.EnforceEvenStricterJobAuthScopeInRunRelatedApis.ValueBool())
	assert.True(t, got.AuditEnforceSettableVar.IsNull())
}

func TestProjectPipelineSettings_ReadOnlySettings(t *testing.T) {
	readOnly := []string{}
	for _, f := range projectPipelineSettingsFields {
		if f.readOnly {
			readOnly = append(readOnly, f.name)
		}
	}
	assert.Equal(t, []string{"allow_projects_to_enable_pipeline_failure_analysis"}, readOnly)
}

func TestProjectPipelineSettingsKeepState(t *testing.T) {
	s := projectPipelineSettingsTestSchema(t)
	existing := tfsdk.State{Schema: s, Raw: projectPipelineSettingsRawOf(t, projectPipelineSettingsUnknownPlan())}
	created := tfsdk.State{Schema: s, Raw: projectPipelineSettingsNullRaw(t)}

	plan := func(state tfsdk.State, stateValue, planValue, configValue types.Bool) types.Bool {
		resp := &planmodifier.BoolResponse{PlanValue: planValue}
		projectPipelineSettingsKeepState{}.PlanModifyBool(context.Background(), planmodifier.BoolRequest{
			State: state, StateValue: stateValue, PlanValue: planValue, ConfigValue: configValue,
		}, resp)
		return resp.PlanValue
	}

	assert.Equal(t, types.BoolValue(true), plan(existing, types.BoolValue(true), types.BoolUnknown(), types.BoolNull()), "a known state value is kept")
	assert.Equal(t, types.BoolNull(), plan(existing, types.BoolNull(), types.BoolUnknown(), types.BoolNull()), "a null state value is kept: no change on every plan")
	assert.Equal(t, types.BoolUnknown(), plan(created, types.BoolNull(), types.BoolUnknown(), types.BoolNull()), "a create has nothing to keep")
	assert.Equal(t, types.BoolValue(false), plan(existing, types.BoolValue(true), types.BoolValue(false), types.BoolValue(false)), "a configured value wins")
}

func TestProjectPipelineSettings_Update_UnappliedSettingIsAnErrorAndStateHoldsTheService(t *testing.T) {
	projectPipelineSettingsFastSettle(t)
	r, mock := projectPipelineSettingsTestResource(t)
	s := projectPipelineSettingsTestSchema(t)

	mock.EXPECT().UpdateBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, nil)
	mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(projectPipelineSettingsServed(false), nil).AnyTimes()

	stateModel := projectPipelineSettingsUnknownPlan()
	stateModel.ID = types.StringValue(projectPipelineSettingsTestProject)
	plan := stateModel
	for _, f := range projectPipelineSettingsFields {
		*f.model(&stateModel) = types.BoolValue(false)
		*f.model(&plan) = types.BoolValue(false)
	}
	plan.EnforceSettableVar = types.BoolValue(true)

	req := resource.UpdateRequest{
		State: tfsdk.State{Schema: s, Raw: projectPipelineSettingsRawOf(t, stateModel)},
		Plan:  tfsdk.Plan{Schema: s, Raw: projectPipelineSettingsRawOf(t, plan)},
	}
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: projectPipelineSettingsRawOf(t, stateModel)}}
	r.Update(context.Background(), req, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "enforce_settable_var")

	var got projectPipelineSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.EnforceSettableVar.ValueBool(), "the state holds what the service reports")
}

func TestProjectPipelineSettings_Write_StopsWhenTheContextIsCancelled(t *testing.T) {
	r, mock := projectPipelineSettingsTestResource(t)
	mock.EXPECT().UpdateBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, nil)
	mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(projectPipelineSettingsServed(false), nil)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m := projectPipelineSettingsUnknownPlan()
	m.EnforceSettableVar = types.BoolValue(true)
	_, err := r.writeSettings(ctx, projectPipelineSettingsTestProject, &m)
	require.ErrorIs(t, err, context.Canceled)
}
