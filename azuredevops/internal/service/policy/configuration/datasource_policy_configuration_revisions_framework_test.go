//go:build all || policy_configuration

package configuration

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestUnitPolicyConfigurationRevisionDataSource_ReadsTheRequestedRevision(t *testing.T) {
	mock := policyConfigurationTestMock(t)
	mock.EXPECT().GetPolicyConfigurationRevision(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.GetPolicyConfigurationRevisionArgs) (*policy.PolicyConfiguration, error) {
			assert.Equal(t, policyConfigurationTestProject, *a.Project)
			assert.Equal(t, 41, *a.ConfigurationId)
			assert.Equal(t, 2, *a.RevisionId)
			return policyConfigurationTestAPI(41, 2), nil
		},
	)

	resp, _ := policyConfigurationTestRead(t, NewPolicyConfigurationRevisionDataSource(), mock, map[string]tftypes.Value{
		"project_id":       policyConfigurationTestStrValue(policyConfigurationTestProject),
		"configuration_id": policyConfigurationTestNumValue(41),
		"revision":         policyConfigurationTestNumValue(2),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got policyConfigurationRevisionDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, policyConfigurationTestProject+"/41/2", got.ID.ValueString())
	assert.Equal(t, int64(41), got.ConfigurationID.ValueInt64())
	assert.Equal(t, int64(2), got.Revision.ValueInt64())
	assert.Equal(t, "Minimum number of reviewers", got.TypeDisplayName.ValueString())
	assert.True(t, got.Enabled.ValueBool())
	assert.False(t, got.Blocking.ValueBool())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	assert.JSONEq(t, policyConfigurationTestSettingsJSON, got.Settings.ValueString())
}

func TestUnitPolicyConfigurationRevisionDataSource_NotFoundAndOtherErrors(t *testing.T) {
	status := http.StatusNotFound
	for name, tc := range map[string]struct {
		err     error
		summary string
	}{
		"not found": {azuredevops.WrappedError{StatusCode: &status}, "Policy configuration revision not found"},
		"other":     {errors.New("boom"), "Error reading policy configuration revision"},
	} {
		t.Run(name, func(t *testing.T) {
			mock := policyConfigurationTestMock(t)
			mock.EXPECT().GetPolicyConfigurationRevision(gomock.Any(), gomock.Any()).Return(nil, tc.err)
			resp, _ := policyConfigurationTestRead(t, NewPolicyConfigurationRevisionDataSource(), mock, map[string]tftypes.Value{
				"project_id":       policyConfigurationTestStrValue(policyConfigurationTestProject),
				"configuration_id": policyConfigurationTestNumValue(41),
				"revision":         policyConfigurationTestNumValue(9),
			})
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, tc.summary, resp.Diagnostics.Errors()[0].Summary())
		})
	}
}

func TestUnitPolicyConfigurationRevisionsDataSource_ListsEveryRevisionInServiceOrder(t *testing.T) {
	mock := policyConfigurationTestMock(t)
	mock.EXPECT().GetPolicyConfigurationRevisions(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.GetPolicyConfigurationRevisionsArgs) (*[]policy.PolicyConfiguration, error) {
			assert.Equal(t, 41, *a.ConfigurationId)
			assert.Nil(t, a.Top)
			assert.Nil(t, a.Skip)
			list := []policy.PolicyConfiguration{*policyConfigurationTestAPI(41, 3), *policyConfigurationTestAPI(41, 2), *policyConfigurationTestAPI(41, 1)}
			return &list, nil
		},
	)

	resp, _ := policyConfigurationTestRead(t, NewPolicyConfigurationRevisionsDataSource(), mock, map[string]tftypes.Value{
		"project_id":       policyConfigurationTestStrValue(policyConfigurationTestProject),
		"configuration_id": policyConfigurationTestNumValue(41),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got policyConfigurationRevisionsDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, policyConfigurationTestProject+"/41", got.ID.ValueString())
	var items []policyConfigurationRevisionItemModel
	require.False(t, got.Revisions.ElementsAs(context.Background(), &items, false).HasError())
	require.Len(t, items, 3)
	assert.Equal(t, []int64{3, 2, 1}, []int64{items[0].Revision.ValueInt64(), items[1].Revision.ValueInt64(), items[2].Revision.ValueInt64()})
	assert.Equal(t, "Minimum number of reviewers", items[0].TypeDisplayName.ValueString())
	assert.Equal(t, "Ada Lovelace", items[0].CreatedBy.ValueString())
	assert.JSONEq(t, policyConfigurationTestSettingsJSON, items[2].Settings.ValueString())
}

func TestUnitPolicyConfigurationRevisionsDataSource_PassesTopAndSkip(t *testing.T) {
	mock := policyConfigurationTestMock(t)
	mock.EXPECT().GetPolicyConfigurationRevisions(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.GetPolicyConfigurationRevisionsArgs) (*[]policy.PolicyConfiguration, error) {
			require.NotNil(t, a.Top)
			require.NotNil(t, a.Skip)
			assert.Equal(t, 5, *a.Top)
			assert.Equal(t, 10, *a.Skip)
			return &[]policy.PolicyConfiguration{}, nil
		},
	)

	resp, _ := policyConfigurationTestRead(t, NewPolicyConfigurationRevisionsDataSource(), mock, map[string]tftypes.Value{
		"project_id":       policyConfigurationTestStrValue(policyConfigurationTestProject),
		"configuration_id": policyConfigurationTestNumValue(41),
		"top":              policyConfigurationTestNumValue(5),
		"skip":             policyConfigurationTestNumValue(10),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got policyConfigurationRevisionsDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Revisions.IsNull(), "an empty history is an empty list, not null")
	assert.Empty(t, got.Revisions.Elements())
}

func TestUnitPolicyConfigurationRevisionsDataSource_Errors(t *testing.T) {
	status := http.StatusNotFound
	for name, tc := range map[string]struct {
		err     error
		summary string
	}{
		"not found": {azuredevops.WrappedError{StatusCode: &status}, "Policy configuration not found"},
		"other":     {errors.New("boom"), "Error reading policy configuration revisions"},
	} {
		t.Run(name, func(t *testing.T) {
			mock := policyConfigurationTestMock(t)
			mock.EXPECT().GetPolicyConfigurationRevisions(gomock.Any(), gomock.Any()).Return(nil, tc.err)
			resp, _ := policyConfigurationTestRead(t, NewPolicyConfigurationRevisionsDataSource(), mock, map[string]tftypes.Value{
				"project_id":       policyConfigurationTestStrValue(policyConfigurationTestProject),
				"configuration_id": policyConfigurationTestNumValue(41),
			})
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, tc.summary, resp.Diagnostics.Errors()[0].Summary())
		})
	}
}
