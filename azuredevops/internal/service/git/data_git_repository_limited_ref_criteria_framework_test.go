//go:build all || git

package git

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/gitextras"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGitRepositoryLimitedRefCriteriaDataSource_read(t *testing.T) {
	fake := &gitLimitedRefFakeClient{getAnswer: &gitextras.LimitedRefCriteria{
		RefExactMatches: []string{"refs/heads/a"},
		RefNamespaces:   []string{"refs/heads/x/", "refs/tags/v/"},
	}}
	resp := gitCommitTestRead(t, NewGitRepositoryLimitedRefCriteriaDataSource(),
		&client.AggregatedClient{GitExtrasClient: fake, Ctx: context.Background()},
		map[string]any{"repository_id": gitLimitedRefTestRepo, "project_id": "proj"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.gets, 1)
	assert.Equal(t, "proj", *fake.gets[0].Project)
	var got gitRepositoryLimitedRefCriteriaDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, gitLimitedRefTestRepo, got.ID.ValueString())
	assert.Equal(t, []string{"refs/heads/a"}, gitLimitedRefTestStringsOf(t, got.RefExactMatches))
	assert.ElementsMatch(t, []string{"refs/heads/x/", "refs/tags/v/"}, gitLimitedRefTestStringsOf(t, got.RefNamespaces))
}

func TestGitRepositoryLimitedRefCriteriaDataSource_readEmptySettings(t *testing.T) {
	fake := &gitLimitedRefFakeClient{getAnswer: &gitextras.LimitedRefCriteria{}}
	resp := gitCommitTestRead(t, NewGitRepositoryLimitedRefCriteriaDataSource(),
		&client.AggregatedClient{GitExtrasClient: fake, Ctx: context.Background()},
		map[string]any{"repository_id": gitLimitedRefTestRepo})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Nil(t, fake.gets[0].Project)
	var got gitRepositoryLimitedRefCriteriaDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.RefExactMatches.IsNull())
	assert.Empty(t, got.RefExactMatches.Elements())
}

func TestGitRepositoryLimitedRefCriteriaDataSource_readErrors(t *testing.T) {
	cases := map[string]struct {
		err         error
		wantSummary string
	}{
		"not found": {azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}, "Repository not found"},
		"failure":   {errors.New("boom"), "Error reading the ref visibility of the repository"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resp := gitCommitTestRead(t, NewGitRepositoryLimitedRefCriteriaDataSource(),
				&client.AggregatedClient{GitExtrasClient: &gitLimitedRefFakeClient{getErr: tc.err}, Ctx: context.Background()},
				map[string]any{"repository_id": gitLimitedRefTestRepo})
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, tc.wantSummary, resp.Diagnostics.Errors()[0].Summary())
		})
	}
}
