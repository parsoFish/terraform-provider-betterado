//go:build all || data_release_definition_source_branches || data_release_definition_tags || data_release_deployment_resource

package release

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func releaseTrackingStrings(t *testing.T, list types.List) []string {
	t.Helper()
	out := []string{}
	for _, v := range list.Elements() {
		s, ok := v.(types.String)
		require.True(t, ok)
		out = append(out, s.ValueString())
	}
	return out
}

func TestReleaseDefinitionSourceBranchesDataSource_ListsBranches(t *testing.T) {
	fake := &releaseTrackingFake{sourceBranches: func() ([]string, error) {
		return []string{"refs/heads/main", "refs/heads/dev"}, nil
	}}
	ds := &releaseDefinitionSourceBranchesDataSource{client: releaseTrackingTestClient(fake, nil)}
	resp := releaseTrackingRead(t, ds, &releaseDefinitionSourceBranchesDataModel{
		ProjectID: types.StringValue("proj-1"), ReleaseDefinitionID: types.Int64Value(7),
		ID: types.StringNull(), SourceBranches: types.ListNull(types.StringType),
	})
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got releaseDefinitionSourceBranchesDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, []string{"refs/heads/main", "refs/heads/dev"}, releaseTrackingStrings(t, got.SourceBranches))
	assert.Equal(t, "release-definition-source-branches-proj-1-7", got.ID.ValueString())
	require.Len(t, fake.sourceBranchesArgs, 1)
	assert.Equal(t, "proj-1", *fake.sourceBranchesArgs[0].Project)
	assert.Equal(t, 7, *fake.sourceBranchesArgs[0].DefinitionID)
}

func TestReleaseDefinitionSourceBranchesDataSource_EmptyAndError(t *testing.T) {
	fake := &releaseTrackingFake{sourceBranches: func() ([]string, error) { return nil, nil }}
	ds := &releaseDefinitionSourceBranchesDataSource{client: releaseTrackingTestClient(fake, nil)}
	cfg := func() *releaseDefinitionSourceBranchesDataModel {
		return &releaseDefinitionSourceBranchesDataModel{
			ProjectID: types.StringValue("p"), ReleaseDefinitionID: types.Int64Value(1),
			ID: types.StringNull(), SourceBranches: types.ListNull(types.StringType),
		}
	}
	resp := releaseTrackingRead(t, ds, cfg())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	var got releaseDefinitionSourceBranchesDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.SourceBranches.IsNull(), "an empty listing is an empty list, not null")
	assert.Empty(t, got.SourceBranches.Elements())

	fake.sourceBranches = func() ([]string, error) { return nil, releaseTrackingNotFound() }
	resp = releaseTrackingRead(t, ds, cfg())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "does not exist")

	unconfigured := &releaseDefinitionSourceBranchesDataSource{}
	resp = releaseTrackingRead(t, unconfigured, cfg())
	require.True(t, resp.Diagnostics.HasError())
}

func TestReleaseDefinitionTagsDataSource_ProjectAndDefinition(t *testing.T) {
	fake := &releaseTrackingFake{
		projectTags:    func() ([]string, error) { return []string{"blue", "green"}, nil },
		definitionTags: func() ([]string, error) { return []string{"blue"}, nil },
	}
	ds := &releaseDefinitionTagsDataSource{client: releaseTrackingTestClient(fake, nil)}
	cfg := func(definition types.Int64) *releaseDefinitionTagsDataModel {
		return &releaseDefinitionTagsDataModel{
			ProjectID: types.StringValue("proj-1"), ReleaseDefinitionID: definition,
			ID: types.StringNull(), Tags: types.ListNull(types.StringType),
		}
	}

	resp := releaseTrackingRead(t, ds, cfg(types.Int64Null()))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	var got releaseDefinitionTagsDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, []string{"blue", "green"}, releaseTrackingStrings(t, got.Tags))
	assert.Equal(t, "release-definition-tags-proj-1", got.ID.ValueString())
	assert.Len(t, fake.projectTagsArgs, 1)
	assert.Empty(t, fake.definitionTagsArgs)

	resp = releaseTrackingRead(t, ds, cfg(types.Int64Value(9)))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, []string{"blue"}, releaseTrackingStrings(t, got.Tags))
	assert.Equal(t, "release-definition-tags-proj-1-9", got.ID.ValueString())
	require.Len(t, fake.definitionTagsArgs, 1)
	assert.Equal(t, 9, *fake.definitionTagsArgs[0].DefinitionID)
}

func TestReleaseDefinitionTagsDataSource_ErrorIsReturned(t *testing.T) {
	fake := &releaseTrackingFake{
		projectTags:    func() ([]string, error) { return nil, errors.New("boom project") },
		definitionTags: func() ([]string, error) { return nil, errors.New("boom definition") },
	}
	ds := &releaseDefinitionTagsDataSource{client: releaseTrackingTestClient(fake, nil)}
	for _, tc := range []struct {
		definition types.Int64
		want       string
	}{
		{types.Int64Null(), "boom project"},
		{types.Int64Value(2), "boom definition"},
	} {
		resp := releaseTrackingRead(t, ds, &releaseDefinitionTagsDataModel{
			ProjectID: types.StringValue("p"), ReleaseDefinitionID: tc.definition,
			ID: types.StringNull(), Tags: types.ListNull(types.StringType),
		})
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.want)
	}
}

func TestReleaseDeploymentResourceDataSource_ReturnsCompactJSON(t *testing.T) {
	fake := &releaseTrackingFake{deploymentRes: func() ([]byte, error) {
		return []byte("{\n  \"id\": 5,\n  \"name\": \"web-01\"\n}\n"), nil
	}}
	ds := &releaseDeploymentResourceDataSource{client: releaseTrackingTestClient(fake, nil)}
	cfg := func() *releaseDeploymentResourceDataModel {
		return &releaseDeploymentResourceDataModel{
			ProjectID: types.StringValue("proj-1"), ResourceID: types.Int64Value(5),
			ID: types.StringNull(), JSONContent: types.StringNull(),
		}
	}
	resp := releaseTrackingRead(t, ds, cfg())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	var got releaseDeploymentResourceDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, `{"id":5,"name":"web-01"}`, got.JSONContent.ValueString())
	assert.Equal(t, "release-deployment-resource-proj-1-5", got.ID.ValueString())
	require.Len(t, fake.deploymentResArgs, 1)
	assert.Equal(t, 5, *fake.deploymentResArgs[0].ResourceID)

	fake.deploymentRes = func() ([]byte, error) { return []byte("not json"), nil }
	resp = releaseTrackingRead(t, ds, cfg())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not valid JSON")

	fake.deploymentRes = func() ([]byte, error) { return nil, releaseTrackingNotFound() }
	resp = releaseTrackingRead(t, ds, cfg())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "does not exist")
}
