//go:build (all || resource_feature_flag) && !exclude_resource_feature_flag

package featuremanagement

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	featuremanagementapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// featureFlagTestStore is an in-memory stand-in for the framework's private state.
type featureFlagTestStore map[string][]byte

func (s featureFlagTestStore) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return s[key], nil
}

func (s featureFlagTestStore) SetKey(_ context.Context, key string, v []byte) diag.Diagnostics {
	s[key] = v
	return nil
}

func featureFlagTestResource(t *testing.T, fc featuremanagementapi.Client) (*FeatureFlagResource, resource.SchemaResponse) {
	t.Helper()
	r := &FeatureFlagResource{client: &client.AggregatedClient{FeatureManagementClient: fc}}
	var sr resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	return r, sr
}

func featureFlagTestPlan(t *testing.T, sr resource.SchemaResponse, m featureFlagModel) tfsdk.Plan {
	t.Helper()
	plan := tfsdk.Plan{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan
}

func TestFeatureFlagCreate_RecordsPriorStateAndKeepsStateWhenTheSettleFails(t *testing.T) {
	featureFlagFastSettle(t)
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	r, sr := featureFlagTestResource(t, mockFC)
	store := featureFlagTestStore{}
	model := featureFlagOrgModel()
	model.State = types.StringValue("enabled")

	// The feature was explicitly disabled before Terraform; the reads never show it enabled.
	gomock.InOrder(
		mockFC.EXPECT().GetFeatureState(gomock.Any(), gomock.Any()).Return(featureFlagState("disabled"), nil),
		mockFC.EXPECT().SetFeatureState(gomock.Any(), gomock.Any()).Return(featureFlagState("enabled"), nil),
	)
	mockFC.EXPECT().SetFeatureState(gomock.Any(), gomock.Any()).Return(featureFlagState("enabled"), nil).AnyTimes()
	mockFC.EXPECT().GetFeatureState(gomock.Any(), gomock.Any()).Return(featureFlagState("disabled"), nil).MinTimes(1)

	state := tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	diags := r.create(context.Background(), featureFlagTestPlan(t, sr, model), store, &state)

	require.True(t, diags.HasError(), "a write the service never shows is an error")
	assert.JSONEq(t, `{"state":"disabled"}`, string(store[featureFlagPriorKey]))
	require.False(t, state.Raw.IsNull(), "state is saved before the settle so the record is not lost")
	var got featureFlagModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.Equal(t, model.FeatureID.ValueString(), got.ID.ValueString())
}

func TestFeatureFlagCreate_AnUnsetFeatureIsRecordedAsUndefined(t *testing.T) {
	featureFlagFastSettle(t)
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	r, sr := featureFlagTestResource(t, mockFC)
	store := featureFlagTestStore{}
	model := featureFlagOrgModel()

	gomock.InOrder(
		mockFC.EXPECT().GetFeatureState(gomock.Any(), gomock.Any()).Return(featureFlagState("undefined"), nil),
		mockFC.EXPECT().SetFeatureState(gomock.Any(), gomock.Any()).Return(featureFlagState("enabled"), nil),
	)
	mockFC.EXPECT().GetFeatureState(gomock.Any(), gomock.Any()).Return(featureFlagState("enabled"), nil).MinTimes(1)

	state := tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	diags := r.create(context.Background(), featureFlagTestPlan(t, sr, model), store, &state)
	require.False(t, diags.HasError(), "%v", diags)
	assert.JSONEq(t, `{"state":"undefined"}`, string(store[featureFlagPriorKey]))
}

func TestFeatureFlagCreate_ReadFailureWritesNothing(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl) // no Set expectation: a write would fail the test
	r, sr := featureFlagTestResource(t, mockFC)
	store := featureFlagTestStore{}
	mockFC.EXPECT().GetFeatureState(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
	state := tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	diags := r.create(context.Background(), featureFlagTestPlan(t, sr, featureFlagOrgModel()), store, &state)
	require.True(t, diags.HasError())
	assert.Empty(t, store)
	assert.True(t, state.Raw.IsNull())
}

func TestFeatureFlagDelete_PutsTheRecordedStateBackAndReadsItBack(t *testing.T) {
	featureFlagFastSettle(t)
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	r, _ := featureFlagTestResource(t, mockFC)
	store := featureFlagTestStore{featureFlagPriorKey: []byte(`{"state":"disabled"}`)}
	model := featureFlagOrgModel()

	mockFC.EXPECT().SetFeatureState(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args featuremanagementapi.SetFeatureStateArgs) (*featuremanagementapi.ContributedFeatureState, error) {
			assert.Equal(t, featuremanagementapi.ContributedFeatureEnabledValueValues.Disabled, *args.Feature.State, "the recorded state is put back, not a default")
			assert.Nil(t, args.Reason, "a restore never sends the configured change reason")
			return featureFlagState("disabled"), nil
		},
	)
	mockFC.EXPECT().GetFeatureState(gomock.Any(), gomock.Any()).Return(featureFlagState("disabled"), nil).MinTimes(2)

	diags := r.restore(context.Background(), &model, store)
	require.False(t, diags.HasError(), "%v", diags)
}

func TestFeatureFlagDelete_ARecordedUndefinedResetsTheFeature(t *testing.T) {
	featureFlagFastSettle(t)
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	r, _ := featureFlagTestResource(t, mockFC)
	store := featureFlagTestStore{featureFlagPriorKey: []byte(`{"state":"undefined"}`)}
	model := featureFlagOrgModel()

	mockFC.EXPECT().SetFeatureState(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args featuremanagementapi.SetFeatureStateArgs) (*featuremanagementapi.ContributedFeatureState, error) {
			assert.Equal(t, featuremanagementapi.ContributedFeatureEnabledValueValues.Undefined, *args.Feature.State)
			return featureFlagState("undefined"), nil
		},
	)
	mockFC.EXPECT().GetFeatureState(gomock.Any(), gomock.Any()).Return(featureFlagState("undefined"), nil).MinTimes(2)
	require.False(t, r.restore(context.Background(), &model, store).HasError())
}

func TestFeatureFlagDelete_RefusedRestoreReturnsTheAPIMessage(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	r, _ := featureFlagTestResource(t, mockFC)
	store := featureFlagTestStore{featureFlagPriorKey: []byte(`{"state":"disabled"}`)}
	model := featureFlagOrgModel()
	mockFC.EXPECT().SetFeatureState(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied by the service"))
	diags := r.restore(context.Background(), &model, store)
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "denied by the service")
}

func TestFeatureFlagDelete_ImportedResourceLeavesTheState(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl) // no expectations: any call fails the test
	r, _ := featureFlagTestResource(t, mockFC)
	model := featureFlagOrgModel()
	diags := r.restore(context.Background(), &model, featureFlagTestStore{})
	assert.False(t, diags.HasError(), "%v", diags)
}
