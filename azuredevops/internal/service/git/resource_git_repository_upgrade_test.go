//go:build all || git

package git

import (
	"context"
	"testing"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/upgradetest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// gitRepositoryPlaceholderParent is the parent a 2.0.2 configuration carried on a repository that
// is not a fork: 2.0.2 required parent_repository_id together with the initialization block.
const gitRepositoryPlaceholderParent = "00000000-0000-0000-0000-000000000000"

// gitRepositoryUpgradeCase is a 2.0.2 repository: the state 2.0.2 wrote (the attributes 2.0.2
// had, `service_connection_id`, `source_type`, `source_url` and `username` empty strings) and the
// configuration that produced it. The service answers with apiRepo(name, fork).
func gitRepositoryUpgradeCase(t *testing.T, fork bool, initType, parentInState, parentInConfig string) upgradetest.Case {
	t.Helper()
	repo := apiRepo("upgraded", fork)
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	gitMock.EXPECT().GetRepositoryWithParent(gomock.Any(), gomock.Any()).Return(repo, nil).AnyTimes()

	initState := map[string]any{
		"init_type": initType, "service_connection_id": "", "source_type": "", "source_url": "", "username": "",
	}
	state := map[string]any{
		"id":             testRepoUUID.String(),
		"project_id":     testProjectUUID.String(),
		"name":           "upgraded",
		"default_branch": "refs/heads/main",
		"disabled":       false,
		"is_fork":        fork,
		"remote_url":     *repo.RemoteUrl,
		"size":           0,
		"ssh_url":        *repo.SshUrl,
		"url":            *repo.Url,
		"web_url":        *repo.WebUrl,
		"initialization": []any{initState},
	}
	config := map[string]any{
		"project_id":     testProjectUUID.String(),
		"name":           "upgraded",
		"initialization": []any{map[string]any{"init_type": initType}},
	}
	if parentInState != "" {
		state["parent_repository_id"] = parentInState
	}
	if parentInConfig != "" {
		config["parent_repository_id"] = parentInConfig
	}
	return upgradetest.Case{
		NewResource: NewGitRepositoryResource,
		Client:      &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()},
		State:       state,
		Config:      config,
	}
}

// A repository that is not a fork, with the placeholder 2.0.2 made every configuration carry,
// plans nothing: it was replaced (and its commits lost) because Read dropped the value.
func TestGitRepositoryUpgrade_placeholderParentOnNonForkPlansNothing(t *testing.T) {
	c := gitRepositoryUpgradeCase(t, false, "Clean", gitRepositoryPlaceholderParent, gitRepositoryPlaceholderParent)
	r := upgradetest.AssertEmptyPlan(t, c)
	parent, set := r.RefreshedString(t, "parent_repository_id")
	assert.True(t, set)
	assert.Equal(t, gitRepositoryPlaceholderParent, parent, "state keeps what the configuration says")
}

// 2.0.2 also accepted the id of a real repository there; it was ignored just the same.
func TestGitRepositoryUpgrade_otherRepositoryAsParentOnNonForkPlansNothing(t *testing.T) {
	c := gitRepositoryUpgradeCase(t, false, "Clean", testParentUUID.String(), testParentUUID.String())
	upgradetest.AssertEmptyPlan(t, c)
}

// Editing the meaningless placeholder is not a reason to destroy the repository.
func TestGitRepositoryUpgrade_changingPlaceholderParentDoesNotReplace(t *testing.T) {
	c := gitRepositoryUpgradeCase(t, false, "Clean", gitRepositoryPlaceholderParent, testParentUUID.String())
	r := upgradetest.Run(t, c)
	assert.Empty(t, r.Errors)
	assert.Empty(t, r.RequiresReplace, "a parent the service never saw must not replace the repository")
	assert.Equal(t, []string{`AttributeName("parent_repository_id")`}, r.Diffs)
}

// A configured parent on a repository that is not a fork is ignored by the service: the plan
// says so.
func TestGitRepositoryUpgrade_warnsThatParentOnNonForkIsIgnored(t *testing.T) {
	c := gitRepositoryUpgradeCase(t, false, "Clean", gitRepositoryPlaceholderParent, gitRepositoryPlaceholderParent)
	r := upgradetest.Run(t, c)
	require.Len(t, r.Warnings, 1)
	assert.Contains(t, r.Warnings[0], "parent_repository_id")
	assert.Contains(t, r.Warnings[0], "not a fork")
}

// A fork keeps its parent: the same configuration plans nothing, and a different parent is a
// replacement.
func TestGitRepositoryUpgrade_forkParent(t *testing.T) {
	same := gitRepositoryUpgradeCase(t, true, "Fork", testParentUUID.String(), testParentUUID.String())
	r := upgradetest.AssertEmptyPlan(t, same)
	assert.Empty(t, r.Warnings, "a fork with its parent has nothing to warn about")

	changed := gitRepositoryUpgradeCase(t, true, "Fork", testParentUUID.String(), "44444444-4444-4444-4444-444444444444")
	got := upgradetest.Run(t, changed)
	assert.Empty(t, got.Errors)
	assert.Equal(t, []string{`AttributeName("parent_repository_id")`}, got.RequiresReplace)
}

// A repository that is not a fork becomes one only through a new repository.
func TestGitRepositoryUpgrade_nonForkBecomingForkReplaces(t *testing.T) {
	c := gitRepositoryUpgradeCase(t, false, "Clean", "", testParentUUID.String())
	cfg := c.Config["initialization"].([]any)[0].(map[string]any)
	cfg["init_type"] = "Fork"
	r := upgradetest.Run(t, c)
	assert.Empty(t, r.Errors)
	assert.NotEmpty(t, r.RequiresReplace)
}

// A repository with no parent in its configuration and none in the service plans nothing.
func TestGitRepositoryUpgrade_noParentPlansNothing(t *testing.T) {
	upgradetest.AssertEmptyPlan(t, gitRepositoryUpgradeCase(t, false, "Clean", "", ""))
}
