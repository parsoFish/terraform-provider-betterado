//go:build (all || resource_feature_flag) && !exclude_resource_feature_flag

package featuremanagement

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	featuremanagementapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	featureFlagTestFeature = "ms.vss-work.agile"
	featureFlagTestProject = "00000000-0000-0000-0000-000000000001"
)

func featureFlagOrgModel() featureFlagModel {
	return featureFlagModel{
		FeatureID:  types.StringValue("ms.vss-web.additional-preview-themes-feature"),
		ScopeName:  types.StringNull(),
		ScopeValue: types.StringNull(),
		State:      types.StringValue("enabled"),
	}
}

func featureFlagState(v featuremanagementapi.ContributedFeatureEnabledValue) *featuremanagementapi.ContributedFeatureState {
	return &featuremanagementapi.ContributedFeatureState{State: &v}
}

func featureFlagFastSettle(t *testing.T) {
	t.Helper()
	oldTimeout, oldInterval, oldRewrite, oldStable := featureFlagSettleTimeout, featureFlagSettleInterval, featureFlagRewriteAfter, featureFlagStableReads
	featureFlagSettleTimeout, featureFlagSettleInterval, featureFlagRewriteAfter, featureFlagStableReads = 300*time.Millisecond, time.Millisecond, 60*time.Millisecond, 2
	t.Cleanup(func() {
		featureFlagSettleTimeout, featureFlagSettleInterval, featureFlagRewriteAfter, featureFlagStableReads = oldTimeout, oldInterval, oldRewrite, oldStable
	})
}

func TestFeatureFlagValidateScope(t *testing.T) {
	cases := []struct {
		name    string
		scope   types.String
		value   types.String
		wantErr string
	}{
		{"both omitted is the organization scope", types.StringNull(), types.StringNull(), ""},
		{"project scope with a project id", types.StringValue("project"), types.StringValue(featureFlagTestProject), ""},
		{"unknown values are deferred", types.StringUnknown(), types.StringUnknown(), ""},
		{"unknown project id is deferred", types.StringValue("project"), types.StringUnknown(), ""},
		{"scope_name without scope_value", types.StringValue("project"), types.StringNull(), "scope_value"},
		{"scope_value without scope_name", types.StringNull(), types.StringValue(featureFlagTestProject), "scope_name"},
		{"host is not a setting scope", types.StringValue("host"), types.StringValue(featureFlagTestProject), "scope_name"},
		{"team is not advertised by any definition", types.StringValue("team"), types.StringValue(featureFlagTestProject), "scope_name"},
		{"empty scope_value", types.StringValue("project"), types.StringValue(""), "scope_value"},
		{"project name is not an id", types.StringValue("project"), types.StringValue("my-project"), "scope_value"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := featureFlagValidateScope(tc.scope, tc.value)
			if tc.wantErr == "" {
				assert.False(t, diags.HasError(), "unexpected error: %v", diags)
				return
			}
			require.True(t, diags.HasError())
			assert.Contains(t, diags[0].Summary()+diags[0].Detail(), tc.wantErr)
		})
	}
}

func TestFeatureFlagIDRoundTrip(t *testing.T) {
	project := featureFlagScope{Name: "project", Value: featureFlagTestProject}
	assert.Equal(t, "ms.vss-work.agile/project/"+featureFlagTestProject, featureFlagID(featureFlagTestFeature, project))
	assert.Equal(t, "ms.vss-work.agile", featureFlagID(featureFlagTestFeature, featureFlagScope{}))

	id, scope, err := parseFeatureFlagID("ms.vss-work.agile/project/" + featureFlagTestProject)
	require.NoError(t, err)
	assert.Equal(t, featureFlagTestFeature, id)
	assert.Equal(t, project, scope)

	id, scope, err = parseFeatureFlagID("ms.vss-work.agile")
	require.NoError(t, err)
	assert.Equal(t, featureFlagTestFeature, id)
	assert.True(t, scope.isOrganization())

	for _, bad := range []string{"", "a/b", "a/b/c/d", "a//c", "a/host/" + featureFlagTestProject, "a/project/not-a-uuid"} {
		_, _, err := parseFeatureFlagID(bad)
		assert.Error(t, err, "id %q must be rejected", bad)
	}
}

func TestFeatureFlagSchemaScopeAndReasonShape(t *testing.T) {
	resp := &resource.SchemaResponse{}
	NewFeatureFlagResource().Schema(context.Background(), resource.SchemaRequest{}, resp)
	attrs := resp.Schema.Attributes

	for _, name := range []string{"scope_name", "scope_value", "change_reason", "change_reason_code"} {
		a := attrs[name].(schema.StringAttribute)
		assert.True(t, a.Optional, "%s must be optional", name)
		assert.False(t, a.Required, "%s must not be required", name)
		assert.False(t, a.Computed, "%s must not be computed", name)
	}
	id := attrs["id"].(schema.StringAttribute)
	assert.True(t, id.Computed)
	assert.False(t, id.Optional)

	reason := attrs["reason"].(schema.StringAttribute)
	assert.True(t, reason.Computed)
	assert.False(t, reason.Optional, "reason is server output, never configurable")
}

func TestFeatureFlagSetOrganizationScopeUsesHostRoute(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := featureFlagOrgModel()
	model.ChangeReason = types.StringValue("why")
	model.ChangeReasonCode = types.StringValue("code")

	mockFC.EXPECT().SetFeatureState(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args featuremanagementapi.SetFeatureStateArgs) (*featuremanagementapi.ContributedFeatureState, error) {
			assert.Equal(t, "ms.vss-web.additional-preview-themes-feature", *args.FeatureId)
			assert.Equal(t, "host", *args.UserScope)
			assert.Equal(t, "why", *args.Reason)
			assert.Equal(t, "code", *args.ReasonCode)
			require.NotNil(t, args.Feature)
			assert.Equal(t, featuremanagementapi.ContributedFeatureEnabledValueValues.Enabled, *args.Feature.State)
			assert.Nil(t, args.Feature.Scope.SettingScope, "organization scope has a null setting scope")
			assert.False(t, *args.Feature.Scope.UserScoped)
			return featureFlagState("enabled"), nil
		},
	)

	diags := setFeatureFlag(ctx, mockFC, &model)
	require.False(t, diags.HasError(), "%v", diags)
}

func TestFeatureFlagSetProjectScopePassesReason(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := testFeatureFlagModel()
	model.ChangeReason = types.StringValue("why")
	model.ChangeReasonCode = types.StringValue("code")

	mockFC.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args featuremanagementapi.SetFeatureStateForScopeArgs) (*featuremanagementapi.ContributedFeatureState, error) {
			assert.Equal(t, "why", *args.Reason)
			assert.Equal(t, "code", *args.ReasonCode)
			assert.Equal(t, "project", *args.Feature.Scope.SettingScope)
			return featureFlagState("enabled"), nil
		},
	)

	diags := setFeatureFlag(ctx, mockFC, &model)
	require.False(t, diags.HasError(), "%v", diags)
}

func TestFeatureFlagSetOmitsUnsetReason(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := testFeatureFlagModel()

	mockFC.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args featuremanagementapi.SetFeatureStateForScopeArgs) (*featuremanagementapi.ContributedFeatureState, error) {
			assert.Nil(t, args.Reason)
			assert.Nil(t, args.ReasonCode)
			return featureFlagState("enabled"), nil
		},
	)

	diags := setFeatureFlag(ctx, mockFC, &model)
	require.False(t, diags.HasError(), "%v", diags)
}

func TestFeatureFlagReadOrganizationScopeUsesHostRoute(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := featureFlagOrgModel()

	mockFC.EXPECT().GetFeatureState(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args featuremanagementapi.GetFeatureStateArgs) (*featuremanagementapi.ContributedFeatureState, error) {
			assert.Equal(t, "ms.vss-web.additional-preview-themes-feature", *args.FeatureId)
			assert.Equal(t, "host", *args.UserScope)
			return featureFlagState("disabled"), nil
		},
	)

	diags := readFeatureFlag(ctx, mockFC, &model)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, "disabled", model.State.ValueString())
	assert.Equal(t, "ms.vss-web.additional-preview-themes-feature", model.ID.ValueString())
}

func TestFeatureFlagReadSetsCompositeID(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := testFeatureFlagModel()

	mockFC.EXPECT().GetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(featureFlagState("enabled"), nil)

	require.False(t, readFeatureFlag(ctx, mockFC, &model).HasError())
	assert.Equal(t, featureFlagTestFeature+"/project/"+featureFlagTestProject, model.ID.ValueString())
}

func TestFeatureFlagDeleteOrganizationScopeResetsToUndefined(t *testing.T) {
	featureFlagFastSettle(t)
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := featureFlagOrgModel()

	mockFC.EXPECT().SetFeatureState(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args featuremanagementapi.SetFeatureStateArgs) (*featuremanagementapi.ContributedFeatureState, error) {
			assert.Equal(t, featuremanagementapi.ContributedFeatureEnabledValueValues.Undefined, *args.Feature.State)
			assert.Nil(t, args.Reason, "a delete never sends the configured change reason")
			return featureFlagState("undefined"), nil
		},
	)
	mockFC.EXPECT().GetFeatureState(gomock.Any(), gomock.Any()).Return(featureFlagState("undefined"), nil).MinTimes(2)

	require.False(t, deleteFeatureFlag(ctx, mockFC, &model).HasError())
}

// The service answers a read with the previous state for a few seconds after a
// write, and different nodes disagree: the write path must wait until the new
// state is served consistently instead of failing or storing a stale read.
func TestFeatureFlagApplyWaitsForStableState(t *testing.T) {
	featureFlagFastSettle(t)
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := testFeatureFlagModel()
	model.State = types.StringValue("disabled")

	mockFC.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(featureFlagState("disabled"), nil)
	gomock.InOrder(
		mockFC.EXPECT().GetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(featureFlagState("undefined"), nil),
		mockFC.EXPECT().GetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(nil, make404Err()),
		mockFC.EXPECT().GetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(featureFlagState("enabled"), nil),
		// one matching read, then a stale node answers: the count starts again
		mockFC.EXPECT().GetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(featureFlagState("disabled"), nil),
		mockFC.EXPECT().GetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(featureFlagState("enabled"), nil),
		mockFC.EXPECT().GetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(featureFlagState("disabled"), nil),
		mockFC.EXPECT().GetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(featureFlagState("disabled"), nil),
	)

	diags := applyFeatureFlag(ctx, mockFC, &model)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, "disabled", model.State.ValueString())
	assert.False(t, model.Reason.IsUnknown(), "computed reason must be known after apply")
	assert.False(t, model.Overridden.IsUnknown(), "computed overridden must be known after apply")
	assert.False(t, model.ID.IsNull())
}

// A write that raced a stale node can be dropped: when the state does not
// settle, the write is issued again.
func TestFeatureFlagApplyReissuesDroppedWrite(t *testing.T) {
	featureFlagFastSettle(t)
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := testFeatureFlagModel()

	writes := 0
	mockFC.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, featuremanagementapi.SetFeatureStateForScopeArgs) (*featuremanagementapi.ContributedFeatureState, error) {
			writes++
			return featureFlagState("enabled"), nil
		},
	).Times(2)
	mockFC.EXPECT().GetFeatureStateForScope(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, featuremanagementapi.GetFeatureStateForScopeArgs) (*featuremanagementapi.ContributedFeatureState, error) {
			if writes < 2 {
				return featureFlagState("undefined"), nil
			}
			return featureFlagState("enabled"), nil
		},
	).AnyTimes()

	diags := applyFeatureFlag(ctx, mockFC, &model)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, 2, writes)
}

func TestFeatureFlagApplyTimesOutWithClearError(t *testing.T) {
	featureFlagFastSettle(t)
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := testFeatureFlagModel()

	mockFC.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(featureFlagState("enabled"), nil).MinTimes(1)
	mockFC.EXPECT().GetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(featureFlagState("undefined"), nil).AnyTimes()

	diags := applyFeatureFlag(ctx, mockFC, &model)
	require.True(t, diags.HasError())
	assert.Contains(t, diags[0].Detail(), `did not reach state "enabled"`)
	assert.Contains(t, diags[0].Detail(), `still reports state "undefined"`)
}

func TestFeatureFlagApplySurfacesWriteError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := testFeatureFlagModel()

	mockFC.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	diags := applyFeatureFlag(ctx, mockFC, &model)
	require.True(t, diags.HasError())
	assert.Contains(t, diags[0].Detail(), "boom")
}

func TestFeatureFlagApplyStopsOnContextCancel(t *testing.T) {
	featureFlagFastSettle(t)
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	ctx, cancel := context.WithCancel(context.Background())
	model := testFeatureFlagModel()

	mockFC.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(featureFlagState("enabled"), nil)
	mockFC.EXPECT().GetFeatureStateForScope(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, featuremanagementapi.GetFeatureStateForScopeArgs) (*featuremanagementapi.ContributedFeatureState, error) {
			cancel()
			return featureFlagState("undefined"), nil
		},
	)

	done := make(chan struct{})
	go func() {
		defer close(done)
		diags := applyFeatureFlag(ctx, mockFC, &model)
		assert.True(t, diags.HasError())
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("apply must stop when the context is cancelled")
	}
}

func featureFlagTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	resp := &resource.SchemaResponse{}
	NewFeatureFlagResource().Schema(context.Background(), resource.SchemaRequest{}, resp)
	return resp.Schema
}

func TestFeatureFlagImportState(t *testing.T) {
	ctx := context.Background()
	sch := featureFlagTestSchema(t)
	newResp := func() *resource.ImportStateResponse {
		return &resource.ImportStateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}}
	}
	r := NewFeatureFlagResource().(resource.ResourceWithImportState)

	t.Run("project scope", func(t *testing.T) {
		resp := newResp()
		r.ImportState(ctx, resource.ImportStateRequest{ID: featureFlagTestFeature + "/project/" + featureFlagTestProject}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got featureFlagModel
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.Equal(t, featureFlagTestFeature, got.FeatureID.ValueString())
		assert.Equal(t, "project", got.ScopeName.ValueString())
		assert.Equal(t, featureFlagTestProject, got.ScopeValue.ValueString())
		assert.Equal(t, featureFlagTestFeature+"/project/"+featureFlagTestProject, got.ID.ValueString())
	})

	t.Run("organization scope", func(t *testing.T) {
		resp := newResp()
		r.ImportState(ctx, resource.ImportStateRequest{ID: featureFlagTestFeature}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got featureFlagModel
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.Equal(t, featureFlagTestFeature, got.FeatureID.ValueString())
		assert.True(t, got.ScopeName.IsNull())
		assert.True(t, got.ScopeValue.IsNull())
	})

	t.Run("malformed id", func(t *testing.T) {
		resp := newResp()
		r.ImportState(ctx, resource.ImportStateRequest{ID: "a/b"}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

// A flag moved from the organization scope to a project (or back) must be
// replaced: the scope attributes are null in state on one side.
func TestFeatureFlagScopeChangeRequiresReplace(t *testing.T) {
	ctx := context.Background()
	sch := featureFlagTestSchema(t)
	objType := sch.Type().TerraformType(ctx)
	nonNullState := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, map[string]tftypes.Value{
		"id": tftypes.NewValue(tftypes.String, "x"), "feature_id": tftypes.NewValue(tftypes.String, "x"),
		"scope_name": tftypes.NewValue(tftypes.String, nil), "scope_value": tftypes.NewValue(tftypes.String, nil),
		"state": tftypes.NewValue(tftypes.String, "enabled"), "change_reason": tftypes.NewValue(tftypes.String, nil),
		"change_reason_code": tftypes.NewValue(tftypes.String, nil), "overridden": tftypes.NewValue(tftypes.Bool, false),
		"reason": tftypes.NewValue(tftypes.String, ""),
	})}
	nullState := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}

	run := func(state tfsdk.State, stateVal, planVal types.String) bool {
		resp := &planmodifier.StringResponse{}
		ffRequiresReplace().PlanModifyString(ctx, planmodifier.StringRequest{
			Path: path.Root("scope_name"), State: state, StateValue: stateVal, PlanValue: planVal,
		}, resp)
		return resp.RequiresReplace
	}

	assert.True(t, run(nonNullState, types.StringNull(), types.StringValue("project")), "gaining a scope replaces")
	assert.True(t, run(nonNullState, types.StringValue("project"), types.StringNull()), "losing a scope replaces")
	assert.False(t, run(nonNullState, types.StringNull(), types.StringNull()), "no change, no replace")
	assert.False(t, run(nullState, types.StringNull(), types.StringValue("project")), "create never replaces")
}

// setFeatureFlag writes the model's planned state once, without waiting for it
// to settle, so a test can assert on the request alone.
func setFeatureFlag(ctx context.Context, fc featuremanagementapi.Client, model *featureFlagModel) diag.Diagnostics {
	var d diag.Diagnostics
	scope := featureFlagScopeOf(model.ScopeName, model.ScopeValue)
	want := featuremanagementapi.ContributedFeatureEnabledValue(model.State.ValueString())
	if err := featureFlagSet(ctx, fc, model.FeatureID.ValueString(), scope, want, model.ChangeReason, model.ChangeReasonCode); err != nil {
		d.AddError("Error setting feature flag", err.Error())
	}
	return d
}
