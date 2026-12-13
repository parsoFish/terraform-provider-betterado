package permissions

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	gitPermissionsTokenRoot   = "repoV2/"
	gitPermissionsBranchRoot  = "refs/heads/"
	gitPermissionsBranchRegex = `(/?refs/heads/)?(.*)+`
)

// buildGitToken builds the Git security namespace token for a project, repository and branch:
//
//	repoV2/#ProjectID#
//	repoV2/#ProjectID#/#RepositoryID#
//	repoV2/#ProjectID#/#RepositoryID#/refs/heads
//	repoV2/#ProjectID#/#RepositoryID#/refs/heads/#BranchID#
func buildGitToken(projectID, repositoryID, branchName string) (string, error) {
	aclToken := gitPermissionsTokenRoot + projectID
	if repositoryID != "" {
		aclToken += "/" + repositoryID
	}
	if branchName != "" {
		if repositoryID == "" {
			return "", fmt.Errorf("unable to create ACL token for branch %q: no repository_id specified", branchName)
		}
		re := regexp.MustCompile(gitPermissionsBranchRegex)
		branchPath := re.FindStringSubmatch(branchName)
		paths := strings.Split(branchPath[len(branchPath)-1], "/")
		encodedPaths := make([]string, len(paths))
		for i, subBranchPath := range paths {
			encoded, err := converter.EncodeUtf16HexString(subBranchPath)
			if err != nil {
				return "", err
			}
			encodedPaths[i] = encoded
		}
		aclToken += "/" + gitPermissionsBranchRoot + strings.Join(encodedPaths, "/")
	}
	return aclToken, nil
}

// gitPermissionsNormalizeBranch drops the refs/heads/ prefix buildGitToken drops,
// so "main" and "refs/heads/main" name the same ACL token.
func gitPermissionsNormalizeBranch(branchName string) string {
	for _, prefix := range []string{"/" + gitPermissionsBranchRoot, gitPermissionsBranchRoot} {
		if strings.HasPrefix(branchName, prefix) {
			return strings.TrimPrefix(branchName, prefix)
		}
	}
	return branchName
}

// parseGitToken is buildGitToken backwards: it recovers project, repository and
// branch from an ACL token, decoding the UTF-16 hex path segments of the branch.
func parseGitToken(token string) (projectID, repositoryID, branchName string, err error) {
	if !strings.HasPrefix(token, gitPermissionsTokenRoot) {
		return "", "", "", fmt.Errorf("ACL token %q does not start with %q", token, gitPermissionsTokenRoot)
	}
	segments := strings.Split(strings.TrimPrefix(token, gitPermissionsTokenRoot), "/")
	if _, err := uuid.Parse(segments[0]); err != nil {
		return "", "", "", fmt.Errorf("the project part of ACL token %q is not a UUID", token)
	}
	projectID = segments[0]
	if len(segments) == 1 {
		return projectID, "", "", nil
	}
	if _, err := uuid.Parse(segments[1]); err != nil {
		return "", "", "", fmt.Errorf("the repository part of ACL token %q is not a UUID", token)
	}
	repositoryID = segments[1]
	if len(segments) == 2 {
		return projectID, repositoryID, "", nil
	}
	rest := segments[2:]
	if len(rest) < 3 || rest[0]+"/"+rest[1]+"/" != gitPermissionsBranchRoot {
		return "", "", "", fmt.Errorf("ACL token %q is not a project, repository or branch token (expected %s<branch> after the repository)", token, gitPermissionsBranchRoot)
	}
	decoded := make([]string, 0, len(rest)-2)
	for _, enc := range rest[2:] {
		part, err := converter.DecodeUtf16HexString(enc)
		if err != nil {
			return "", "", "", fmt.Errorf("decoding branch part %q of ACL token %q: %w", enc, token, err)
		}
		decoded = append(decoded, part)
	}
	return projectID, repositoryID, strings.Join(decoded, "/"), nil
}

// parseGitPermissionsID splits the resource ID "<token>/<principal>". The token
// holds slashes and the principal (a subject descriptor) holds none, so the ID is
// split at its last slash.
func parseGitPermissionsID(id string) (token, principal string, err error) {
	i := strings.LastIndex(id, "/")
	if i <= 0 || i == len(id)-1 {
		return "", "", fmt.Errorf("unexpected ID format (%q), expected: <acl token>/<principal descriptor>", id)
	}
	return id[:i], id[i+1:], nil
}

// newGitPermissionsNamespace builds the Git repositories security namespace for the token of a
// project, repository or branch (a null or unknown value reads as "").
func newGitPermissionsNamespace(ctx context.Context, c *client.AggregatedClient, projectID, repositoryID, branchName string) (*securityhelper.SecurityNamespace, error) {
	token, err := buildGitToken(projectID, repositoryID, branchName)
	if err != nil {
		return nil, err
	}
	return securityhelper.NewSecurityNamespace(
		ctx,
		c,
		securityhelper.SecurityNamespaceIDValues.GitRepositories,
		func(_ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}
