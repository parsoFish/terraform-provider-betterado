//go:build all || git

package git

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func gitRepositoryBranchesTestConfig() gitRepositoryBranchesModel {
	return gitRepositoryBranchesModel{
		ID:              types.StringNull(),
		ProjectID:       types.StringValue(gitPullRequestStatusTestProject),
		RepositoryID:    types.StringValue(gitPullRequestStatusTestRepo),
		BaseVersion:     types.StringNull(),
		BaseVersionType: types.StringNull(),
		Branches:        types.ListNull(types.ObjectType{AttrTypes: gitRepositoryBranchesItemAttrTypes}),
	}
}

func gitRepositoryBranchesTestAPI() *[]git.GitBranchStats {
	return &[]git.GitBranchStats{
		{
			Name: converter.String("main"), IsBaseVersion: converter.Bool(true),
			Commit: &git.GitCommitRef{CommitId: converter.String("1111111111111111111111111111111111111111")},
		},
		{
			Name: converter.String("feature"), AheadCount: converter.Int(2), BehindCount: converter.Int(1),
			Commit: &git.GitCommitRef{CommitId: converter.String("2222222222222222222222222222222222222222")},
		},
	}
}

func TestGitRepositoryBranchesDataSource_listsTheBranches(t *testing.T) {
	gitMock := gitPullRequestStatusTestMock(t)
	// Without a base version none is sent: the service compares with the default branch.
	gitMock.EXPECT().GetBranches(gomock.Any(), git.GetBranchesArgs{
		Project: converter.String(gitPullRequestStatusTestProject), RepositoryId: converter.String(gitPullRequestStatusTestRepo),
	}).Return(gitRepositoryBranchesTestAPI(), nil)

	resp, got := gitPullRequestStatusTestRead(t, NewGitRepositoryBranchesDataSource(), gitMock, gitRepositoryBranchesTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, gitPullRequestStatusTestRepo+"/branches", got.ID.ValueString())
	items := got.Branches.Elements()
	require.Len(t, items, 2)
	a := items[0].(types.Object).Attributes()
	assert.Equal(t, "main", a["name"].(types.String).ValueString())
	assert.Equal(t, "1111111111111111111111111111111111111111", a["commit_id"].(types.String).ValueString())
	assert.True(t, a["is_base_version"].(types.Bool).ValueBool())
	assert.Equal(t, int64(0), a["ahead_count"].(types.Int64).ValueInt64(), "a count the service leaves out is 0")
	b := items[1].(types.Object).Attributes()
	assert.Equal(t, "feature", b["name"].(types.String).ValueString())
	assert.False(t, b["is_base_version"].(types.Bool).ValueBool())
	assert.Equal(t, int64(2), b["ahead_count"].(types.Int64).ValueInt64())
	assert.Equal(t, int64(1), b["behind_count"].(types.Int64).ValueInt64())
}

func TestGitRepositoryBranchesDataSource_comparesWithABaseVersion(t *testing.T) {
	for name, tc := range map[string]struct {
		versionType types.String
		want        git.GitVersionType
	}{
		"a branch by default": {types.StringNull(), git.GitVersionTypeValues.Branch},
		"a tag":               {types.StringValue("tag"), git.GitVersionTypeValues.Tag},
		"a commit":            {types.StringValue("commit"), git.GitVersionTypeValues.Commit},
	} {
		t.Run(name, func(t *testing.T) {
			gitMock := gitPullRequestStatusTestMock(t)
			var sent git.GetBranchesArgs
			gitMock.EXPECT().GetBranches(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ interface{}, args git.GetBranchesArgs) (*[]git.GitBranchStats, error) {
					sent = args
					return gitRepositoryBranchesTestAPI(), nil
				},
			)
			cfg := gitRepositoryBranchesTestConfig()
			cfg.BaseVersion = types.StringValue("v1")
			cfg.BaseVersionType = tc.versionType
			resp, _ := gitPullRequestStatusTestRead(t, NewGitRepositoryBranchesDataSource(), gitMock, cfg)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, "v1", *sent.BaseVersionDescriptor.Version)
			assert.Equal(t, tc.want, *sent.BaseVersionDescriptor.VersionType)
		})
	}
}

func TestGitRepositoryBranchesDataSource_noBranchesIsAnEmptyList(t *testing.T) {
	gitMock := gitPullRequestStatusTestMock(t)
	gitMock.EXPECT().GetBranches(gomock.Any(), gomock.Any()).Return(&[]git.GitBranchStats{}, nil)
	resp, got := gitPullRequestStatusTestRead(t, NewGitRepositoryBranchesDataSource(), gitMock, gitRepositoryBranchesTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, got.Branches.IsNull())
	assert.Empty(t, got.Branches.Elements())
}

func TestGitRepositoryBranchesDataSource_errors(t *testing.T) {
	t.Run("the service fails", func(t *testing.T) {
		gitMock := gitPullRequestStatusTestMock(t)
		gitMock.EXPECT().GetBranches(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestStatusTestServerError)
		resp, _ := gitPullRequestStatusTestRead(t, NewGitRepositoryBranchesDataSource(), gitMock, gitRepositoryBranchesTestConfig())
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("a repository that does not exist is an error", func(t *testing.T) {
		gitMock := gitPullRequestStatusTestMock(t)
		gitMock.EXPECT().GetBranches(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestStatusTestHTTP(404))
		resp, _ := gitPullRequestStatusTestRead(t, NewGitRepositoryBranchesDataSource(), gitMock, gitRepositoryBranchesTestConfig())
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestGitRepositoryBranchesDataSource_aVersionTypeNeedsAVersion(t *testing.T) {
	validate := func(cfg gitRepositoryBranchesModel) bool {
		ctx := context.Background()
		ds := NewGitRepositoryBranchesDataSource().(datasource.DataSourceWithConfigValidators)
		var schemaResp datasource.SchemaResponse
		ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
		s := schemaResp.Schema
		st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
		require.False(t, st.Set(ctx, &cfg).HasError())
		failed := false
		for _, v := range ds.ConfigValidators(ctx) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(ctx, datasource.ValidateConfigRequest{Config: tfsdk.Config{Schema: s, Raw: st.Raw}}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}

	cfg := gitRepositoryBranchesTestConfig()
	assert.False(t, validate(cfg), "neither is set")
	cfg.BaseVersion = types.StringValue("v1")
	assert.False(t, validate(cfg), "a version alone")
	cfg.BaseVersionType = types.StringValue("tag")
	assert.False(t, validate(cfg), "both")
	cfg.BaseVersion = types.StringNull()
	assert.True(t, validate(cfg), "a type alone")
}
