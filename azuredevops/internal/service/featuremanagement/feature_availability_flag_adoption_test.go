//go:build all || featuremanagement

package featuremanagement

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	featureavailabilityapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featureavailability"
	"github.com/stretchr/testify/require"
)

// featureAvailabilityTestStore is an in-memory stand-in for the framework's private state.
type featureAvailabilityTestStore map[string][]byte

func (s featureAvailabilityTestStore) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return s[key], nil
}

func (s featureAvailabilityTestStore) SetKey(_ context.Context, key string, v []byte) diag.Diagnostics {
	s[key] = v
	return nil
}

func TestFeatureAvailabilityFlagResource_createRecordsThePriorStateAndKeepsStateWhenTheSettleFails(t *testing.T) {
	f := &featureAvailabilityFakeClient{
		patchResp: featureAvailabilityTestFlag("On", "On"), // stale: the write response does not show Off
		getResponses: []*featureavailabilityapi.FeatureFlag{
			featureAvailabilityTestFlag("On", "On"), // the adoption read: explicitly On before Terraform
		},
	}
	r := featureAvailabilityTestResource(f)
	sch := featureAvailabilityTestSchema(t).Schema
	store := featureAvailabilityTestStore{}
	plan := featureAvailabilityTestPlan(featureAvailabilityTestModel("Off"))

	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	diags := r.create(context.Background(), tfsdk.Plan{Schema: sch, Raw: featureAvailabilityTestRaw(t, plan)}, store, &state)

	require.True(t, diags.HasError(), "a write the service never shows is an error")
	require.JSONEq(t, `{"explicit_state":"On"}`, string(store[featureAvailabilityFlagPriorKey]))
	require.False(t, state.Raw.IsNull(), "state is saved before the settle so the record is not lost")
	var got featureAvailabilityFlagResourceModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	require.Equal(t, "Test.Flag", got.ID.ValueString())
}

func TestFeatureAvailabilityFlagResource_createReadFailureWritesNothing(t *testing.T) {
	f := &featureAvailabilityFakeClient{getErr: featureAvailabilityTestStatusErr(http.StatusForbidden)}
	r := featureAvailabilityTestResource(f)
	sch := featureAvailabilityTestSchema(t).Schema
	store := featureAvailabilityTestStore{}
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	diags := r.create(context.Background(), tfsdk.Plan{Schema: sch, Raw: featureAvailabilityTestRaw(t, featureAvailabilityTestPlan(featureAvailabilityTestModel("On")))}, store, &state)
	require.True(t, diags.HasError())
	require.Empty(t, store)
	require.Empty(t, f.patches)
}

func TestFeatureAvailabilityFlagResource_deletePutsTheRecordedStateBackAndReadsItBack(t *testing.T) {
	f := &featureAvailabilityFakeClient{
		patchResp:    featureAvailabilityTestFlag("On", "On"),
		getResponses: []*featureavailabilityapi.FeatureFlag{featureAvailabilityTestFlag("On", "On")},
	}
	r := featureAvailabilityTestResource(f)
	store := featureAvailabilityTestStore{featureAvailabilityFlagPriorKey: []byte(`{"explicit_state":"On"}`)}
	stored := featureAvailabilityTestStored("Off")
	stored.UserEmail = types.StringValue("someone@example.invalid")
	stored.SetAtApplicationLevelAlso = types.BoolValue(true)

	diags := r.restore(context.Background(), stored, store)
	require.False(t, diags.HasError(), "%v", diags)
	require.Len(t, f.patches, 1)
	require.Equal(t, "On", *f.patches[0].State.State, "the recorded state is put back, not Undefined")
	require.Equal(t, "someone@example.invalid", *f.patches[0].UserEmail)
	require.True(t, *f.patches[0].SetAtApplicationLevelAlso)
	require.NotEmpty(t, f.getKind, "the state is read back")
}

func TestFeatureAvailabilityFlagResource_deleteWithARecordedUndefinedSetsUndefined(t *testing.T) {
	f := &featureAvailabilityFakeClient{
		patchResp:    featureAvailabilityTestFlag("Undefined", "On"),
		getResponses: []*featureavailabilityapi.FeatureFlag{featureAvailabilityTestFlag("Undefined", "On")},
	}
	r := featureAvailabilityTestResource(f)
	store := featureAvailabilityTestStore{featureAvailabilityFlagPriorKey: []byte(`{"explicit_state":"Undefined"}`)}
	require.False(t, r.restore(context.Background(), featureAvailabilityTestStored("Off"), store).HasError())
	require.Equal(t, "Undefined", *f.patches[0].State.State)
}

func TestFeatureAvailabilityFlagResource_deleteRefusedRestoreReturnsTheAPIMessage(t *testing.T) {
	f := &featureAvailabilityFakeClient{patchErr: featureAvailabilityTestStatusErr(http.StatusForbidden)}
	r := featureAvailabilityTestResource(f)
	store := featureAvailabilityTestStore{featureAvailabilityFlagPriorKey: []byte(`{"explicit_state":"On"}`)}
	diags := r.restore(context.Background(), featureAvailabilityTestStored("Off"), store)
	require.True(t, diags.HasError())
	require.Contains(t, diags.Errors()[0].Detail(), "403")
}

func TestFeatureAvailabilityFlagResource_deleteOfAGoneFlagIsNotAnError(t *testing.T) {
	f := &featureAvailabilityFakeClient{patchErr: featureAvailabilityTestStatusErr(http.StatusNotFound)}
	r := featureAvailabilityTestResource(f)
	store := featureAvailabilityTestStore{featureAvailabilityFlagPriorKey: []byte(`{"explicit_state":"On"}`)}
	require.False(t, r.restore(context.Background(), featureAvailabilityTestStored("Off"), store).HasError())
}

func TestFeatureAvailabilityFlagResource_deleteOfAnImportedResourceLeavesTheState(t *testing.T) {
	f := &featureAvailabilityFakeClient{}
	r := featureAvailabilityTestResource(f)
	require.False(t, r.restore(context.Background(), featureAvailabilityTestStored("Off"), featureAvailabilityTestStore{}).HasError())
	require.Empty(t, f.patches)
	require.Empty(t, f.getKind)
}
