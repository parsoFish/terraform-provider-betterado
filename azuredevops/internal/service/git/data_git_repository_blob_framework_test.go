//go:build all || git

package git

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const gitRepositoryBlobTestSHA = "a94a8fe5ccb19ba61c4c0873d391e987982fbbd3"

func gitRepositoryBlobTestConfig(sha string) gitRepositoryBlobModel {
	return gitRepositoryBlobModel{
		ID:           types.StringNull(),
		ProjectID:    types.StringValue(gitPullRequestStatusTestProject),
		RepositoryID: types.StringValue(gitPullRequestStatusTestRepo),
		SHA1:         types.StringValue(sha),
		ObjectID:     types.StringNull(),
		Size:         types.Int64Null(),
	}
}

func TestGitRepositoryBlobDataSource_readsTheBlob(t *testing.T) {
	gitMock := gitPullRequestStatusTestMock(t)
	size := uint64(1234)
	gitMock.EXPECT().GetBlob(gomock.Any(), git.GetBlobArgs{
		Project: converter.String(gitPullRequestStatusTestProject), RepositoryId: converter.String(gitPullRequestStatusTestRepo),
		Sha1: converter.String(gitRepositoryBlobTestSHA),
	}).Return(&git.GitBlobRef{ObjectId: converter.String(gitRepositoryBlobTestSHA), Size: &size}, nil)

	// An upper case SHA-1 is the same blob; the service is asked with the lower case one.
	resp, got := gitPullRequestStatusTestRead(t, NewGitRepositoryBlobDataSource(), gitMock, gitRepositoryBlobTestConfig(strings.ToUpper(gitRepositoryBlobTestSHA)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, gitPullRequestStatusTestRepo+"/"+gitRepositoryBlobTestSHA, got.ID.ValueString())
	assert.Equal(t, gitRepositoryBlobTestSHA, got.ObjectID.ValueString())
	assert.Equal(t, int64(1234), got.Size.ValueInt64())
}

func TestGitRepositoryBlobDataSource_aBlobWithoutASizeHasNone(t *testing.T) {
	gitMock := gitPullRequestStatusTestMock(t)
	gitMock.EXPECT().GetBlob(gomock.Any(), gomock.Any()).Return(&git.GitBlobRef{ObjectId: converter.String(gitRepositoryBlobTestSHA)}, nil)
	resp, got := gitPullRequestStatusTestRead(t, NewGitRepositoryBlobDataSource(), gitMock, gitRepositoryBlobTestConfig(gitRepositoryBlobTestSHA))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.Size.IsNull())
}

func TestGitRepositoryBlobDataSource_errors(t *testing.T) {
	t.Run("the blob does not exist", func(t *testing.T) {
		gitMock := gitPullRequestStatusTestMock(t)
		gitMock.EXPECT().GetBlob(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestStatusTestHTTP(404))
		resp, _ := gitPullRequestStatusTestRead(t, NewGitRepositoryBlobDataSource(), gitMock, gitRepositoryBlobTestConfig(gitRepositoryBlobTestSHA))
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("the service answers with nothing", func(t *testing.T) {
		gitMock := gitPullRequestStatusTestMock(t)
		gitMock.EXPECT().GetBlob(gomock.Any(), gomock.Any()).Return(&git.GitBlobRef{}, nil)
		resp, _ := gitPullRequestStatusTestRead(t, NewGitRepositoryBlobDataSource(), gitMock, gitRepositoryBlobTestConfig(gitRepositoryBlobTestSHA))
		assert.True(t, resp.Diagnostics.HasError())
	})
	for _, bad := range []string{"", "abc", gitRepositoryBlobTestSHA + "0", strings.Repeat("g", 40)} {
		t.Run("the SHA-1 "+bad, func(t *testing.T) {
			// The service is never asked.
			resp, _ := gitPullRequestStatusTestRead(t, NewGitRepositoryBlobDataSource(), gitPullRequestStatusTestMock(t), gitRepositoryBlobTestConfig(bad))
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestGitRepositoryBlobSHA1_acceptsOnlyFortyHexDigits(t *testing.T) {
	assert.True(t, gitRepositoryBlobSHA1.MatchString(gitRepositoryBlobTestSHA))
	assert.True(t, gitRepositoryBlobSHA1.MatchString(strings.ToUpper(gitRepositoryBlobTestSHA)))
	for _, bad := range []string{"", "a94a8fe5", gitRepositoryBlobTestSHA + "0", " " + gitRepositoryBlobTestSHA, strings.Repeat("z", 40)} {
		assert.False(t, gitRepositoryBlobSHA1.MatchString(bad), bad)
	}
}
