//go:build all || permissions

package permissions

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	gitPermissionsTestProject = "11111111-2222-3333-4444-555555555555"
	gitPermissionsTestRepo    = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	gitPermissionsTestGroup   = "vssgp.Uy0xLTktMTIzNDU2"
)

func TestGitPermissionsToken_roundTrip(t *testing.T) {
	cases := []struct {
		name, repo, branch string
	}{
		{"project", "", ""},
		{"repository", gitPermissionsTestRepo, ""},
		{"branch", gitPermissionsTestRepo, "main"},
		{"nested branch", gitPermissionsTestRepo, "feature/new-thing"},
		{"non ascii branch", gitPermissionsTestRepo, "fix/ünï"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			token, err := buildGitToken(gitPermissionsTestProject, tc.repo, tc.branch)
			require.NoError(t, err)

			project, repo, branch, err := parseGitToken(token)
			require.NoError(t, err)
			assert.Equal(t, gitPermissionsTestProject, project)
			assert.Equal(t, tc.repo, repo)
			assert.Equal(t, tc.branch, branch)
		})
	}
}

func TestGitPermissionsToken_prefixedBranchReadsBackWithoutPrefix(t *testing.T) {
	token, err := buildGitToken(gitPermissionsTestProject, gitPermissionsTestRepo, "refs/heads/release/1.0")
	require.NoError(t, err)
	plain, err := buildGitToken(gitPermissionsTestProject, gitPermissionsTestRepo, "release/1.0")
	require.NoError(t, err)
	assert.Equal(t, plain, token)

	_, _, branch, err := parseGitToken(token)
	require.NoError(t, err)
	assert.Equal(t, "release/1.0", branch)
}

func TestGitPermissionsToken_branchWithoutRepositoryRejected(t *testing.T) {
	_, err := buildGitToken(gitPermissionsTestProject, "", "main")
	require.Error(t, err)
}

func TestGitPermissionsToken_parseRejects(t *testing.T) {
	for name, token := range map[string]string{
		"wrong namespace":      "repoV1/" + gitPermissionsTestProject,
		"project not a uuid":   "repoV2/not-a-uuid",
		"repository not uuid":  "repoV2/" + gitPermissionsTestProject + "/repo",
		"unknown path":         "repoV2/" + gitPermissionsTestProject + "/" + gitPermissionsTestRepo + "/refs/tags/x",
		"refs/heads no branch": "repoV2/" + gitPermissionsTestProject + "/" + gitPermissionsTestRepo + "/refs/heads",
		"branch not hex":       "repoV2/" + gitPermissionsTestProject + "/" + gitPermissionsTestRepo + "/refs/heads/zz",
	} {
		t.Run(name, func(t *testing.T) {
			_, _, _, err := parseGitToken(token)
			require.Error(t, err)
		})
	}
}

func TestGitPermissionsNormalizeBranch(t *testing.T) {
	assert.Equal(t, "main", gitPermissionsNormalizeBranch("main"))
	assert.Equal(t, "main", gitPermissionsNormalizeBranch("refs/heads/main"))
	assert.Equal(t, "main", gitPermissionsNormalizeBranch("/refs/heads/main"))
	assert.Equal(t, "/main", gitPermissionsNormalizeBranch("/main"))
	assert.Equal(t, "", gitPermissionsNormalizeBranch(""))
}

func TestParseGitPermissionsID_splitsAtTheLastSlash(t *testing.T) {
	token := "repoV2/" + gitPermissionsTestProject + "/" + gitPermissionsTestRepo
	gotToken, gotPrincipal, err := parseGitPermissionsID(token + "/" + gitPermissionsTestGroup)
	require.NoError(t, err)
	assert.Equal(t, token, gotToken)
	assert.Equal(t, gitPermissionsTestGroup, gotPrincipal)

	for _, bad := range []string{"", "nogroup", "/" + gitPermissionsTestGroup, token + "/"} {
		_, _, err := parseGitPermissionsID(bad)
		assert.Error(t, err, "id %q", bad)
	}
}
