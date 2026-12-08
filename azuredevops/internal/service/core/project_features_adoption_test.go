//go:build all || core

package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
)

func projectFeaturesStates(boards, artifacts string) *featuremanagement.ContributedFeatureStateQuery {
	return projectFeaturesQueryResult(map[ProjectFeatureType]string{"boards": boards, "artifacts": artifacts})
}

// Create records the state every managed feature had, and keeps the resource in state with the
// record when the reads that confirm the write never show it.
func TestProjectFeaturesResource_Create_RecordsPriorAndKeepsStateWhenTheReadBackFails(t *testing.T) {
	projectFeaturesFastPolling(t, 20*time.Millisecond)
	agg, fm := projectFeaturesTestMocks(t)
	r, state, plan := projectFeaturesResourceSchema(t)
	r.client = agg

	gomock.InOrder(
		fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).Return(projectFeaturesStates("enabled", "enabled"), nil),
		fm.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(projectFeaturesSetResult("disabled"), nil),
		fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).Return(projectFeaturesStates("enabled", "enabled"), nil).AnyTimes(),
	)

	m := projectFeaturesModelOf(t, "", map[string]string{"boards": "disabled"})
	resp := &resource.CreateResponse{State: state}
	projectFeaturesInitPrivate(resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: projectFeaturesPlanOf(t, plan, m)}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "state must be saved once a write was accepted")
	assert.True(t, resp.State.Raw.IsFullyKnown())
	raw, diags := resp.Private.GetKey(context.Background(), projectFeaturesPriorKey)
	require.False(t, diags.HasError())
	assert.JSONEq(t, `{"boards":"enabled"}`, string(raw), "only the managed feature is recorded, with the state it had")
}

// A write the service refused changed nothing: nothing is tracked.
func TestProjectFeaturesResource_Create_TracksNothingWhenTheFirstWriteIsRefused(t *testing.T) {
	agg, fm := projectFeaturesTestMocks(t)
	r, state, plan := projectFeaturesResourceSchema(t)
	r.client = agg
	fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).Return(projectFeaturesStates("enabled", "enabled"), nil)
	fm.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))

	m := projectFeaturesModelOf(t, "", map[string]string{"boards": "disabled"})
	resp := &resource.CreateResponse{State: state}
	projectFeaturesInitPrivate(resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: projectFeaturesPlanOf(t, plan, m)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

// projectFeaturesCreated adopts a project whose boards were enabled and artifacts disabled and
// writes both the other way. It returns the resource, the create response (which carries the
// private record) and the mock for Delete's expectations.
func projectFeaturesCreated(t *testing.T) (*ProjectFeaturesResource, *resource.CreateResponse, *azdosdkmocks.MockFeaturemanagementClient) {
	t.Helper()
	projectFeaturesFastPolling(t, 50*time.Millisecond)
	agg, fm := projectFeaturesTestMocks(t)
	r, state, plan := projectFeaturesResourceSchema(t)
	r.client = agg

	fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).Return(projectFeaturesStates("enabled", "disabled"), nil)
	fm.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args featuremanagement.SetFeatureStateForScopeArgs) (*featuremanagement.ContributedFeatureState, error) {
			return &featuremanagement.ContributedFeatureState{State: args.Feature.State}, nil
		},
	).Times(2)
	fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).Return(projectFeaturesStates("disabled", "enabled"), nil).Times(2)

	m := projectFeaturesModelOf(t, "", map[string]string{"boards": "disabled", "artifacts": "enabled"})
	resp := &resource.CreateResponse{State: state}
	projectFeaturesInitPrivate(resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: projectFeaturesPlanOf(t, plan, m)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return r, resp, fm
}

func projectFeaturesDelete(t *testing.T, r *ProjectFeaturesResource, created *resource.CreateResponse) *resource.DeleteResponse {
	t.Helper()
	_, state, _ := projectFeaturesResourceSchema(t)
	prior := projectFeaturesModelOf(t, projectFeaturesTestProjectID, map[string]string{"boards": "disabled", "artifacts": "enabled"})
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: projectFeaturesStateOf(t, state, prior), Private: created.Private}, resp)
	return resp
}

// Delete puts each feature back to the state it had before the resource wrote it (not to
// "enabled") and reads the states back.
func TestProjectFeaturesResource_Delete_PutsTheRecordedStatesBackAndReadsThemBack(t *testing.T) {
	r, created, fm := projectFeaturesCreated(t)

	sent := map[string]string{}
	fm.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args featuremanagement.SetFeatureStateForScopeArgs) (*featuremanagement.ContributedFeatureState, error) {
			sent[*args.FeatureId] = string(*args.Feature.State)
			return &featuremanagement.ContributedFeatureState{State: args.Feature.State}, nil
		},
	).Times(2)
	// two stable reads in the write's own settle, one more for the restore's read-back
	fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).Return(projectFeaturesStates("enabled", "disabled"), nil).Times(3)

	resp := projectFeaturesDelete(t, r, created)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, sent, 2)
	assert.Equal(t, "disabled", sent[projectFeatureNameMapReverse["artifacts"]], "artifacts were disabled before: not reset to enabled")
	assert.Equal(t, "enabled", sent[projectFeatureNameMapReverse["boards"]])
}

// A restore the service refuses is an error that carries the API's message.
func TestProjectFeaturesResource_Delete_ReturnsTheAPIErrorOfARefusedRestore(t *testing.T) {
	r, created, fm := projectFeaturesCreated(t)
	fm.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF400: feature locked by licence"))

	resp := projectFeaturesDelete(t, r, created)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "TF400: feature locked by licence")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "features of project")
}

// A service that keeps showing the changed state is an error that names the recorded value.
func TestProjectFeaturesResource_Delete_NamesWhatCouldNotBePutBack(t *testing.T) {
	r, created, fm := projectFeaturesCreated(t)
	fm.EXPECT().SetFeatureStateForScope(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args featuremanagement.SetFeatureStateForScopeArgs) (*featuremanagement.ContributedFeatureState, error) {
			return &featuremanagement.ContributedFeatureState{State: args.Feature.State}, nil
		},
	).Times(2)
	fm.EXPECT().QueryFeatureStates(gomock.Any(), gomock.Any()).Return(projectFeaturesStates("disabled", "enabled"), nil).AnyTimes()

	resp := projectFeaturesDelete(t, r, created)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), `"artifacts":"disabled"`)
}

// An imported resource has no record: Delete leaves the features as they are.
func TestProjectFeaturesResource_Delete_ImportedLeavesTheFeatures(t *testing.T) {
	agg, _ := projectFeaturesTestMocks(t) // any API call fails the test: no expectation is set
	r, state, _ := projectFeaturesResourceSchema(t)
	r.client = agg
	m := projectFeaturesModelOf(t, projectFeaturesTestProjectID, map[string]string{"boards": "disabled"})
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: projectFeaturesStateOf(t, state, m)}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}
