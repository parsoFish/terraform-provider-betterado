package git

// git_repository_helpers.go — helpers shared by the git resources and data sources.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// ---------------------------------------------------------------------------
// Repository init type enum (used by schema + framework expand logic)
// ---------------------------------------------------------------------------

// RepoInitType strategy for initializing the repo.
type RepoInitType string

type repoInitTypeValuesType struct {
	Uninitialized RepoInitType
	Clean         RepoInitType
	Fork          RepoInitType
	Import        RepoInitType
}

// RepoInitTypeValues enum of strategy for initializing the repo.
var RepoInitTypeValues = repoInitTypeValuesType{
	Uninitialized: "Uninitialized",
	Clean:         "Clean",
	Fork:          "Fork",
	Import:        "Import",
}

// repoInitializationMeta is a helper type that carries transient info used only during
// repository creation / import operations.
type repoInitializationMeta struct {
	initType            string
	sourceType          string
	sourceURL           string
	serviceConnectionID string
	userName            string
	password            string

	// Optional import / fork settings; nil or empty means "not configured".
	sourceOverwrite                  *bool
	deleteServiceEndpointAfterImport *bool
	sourceRef                        string
	tfvcPath                         string
	tfvcImportHistory                *bool
	tfvcImportHistoryDurationInDays  *int
}

// ---------------------------------------------------------------------------
// Branch ref constants and helper (used by framework branch resource)
// ---------------------------------------------------------------------------

const (
	REF_BRANCH_PREFIX = "refs/heads/"
	REF_TAG_PREFIX    = "refs/tags/"
)

func withPrefix(prefix, name string) string {
	if strings.HasPrefix(name, prefix) {
		return name
	}
	return prefix + name
}

// ---------------------------------------------------------------------------
// Repository CRUD helpers (used by framework git_repository resource)
// ---------------------------------------------------------------------------

// waitForBranch polls until the repository's default branch is set.
func waitForBranch(ctx context.Context, clients *client.AggregatedClient, repoName *string, projectID fmt.Stringer, timeout time.Duration) error {
	err := retry.Until(ctx, retry.Options{
		What:    fmt.Sprintf("repository %s to have a default branch", *repoName),
		Timeout: timeout,
		Delay:   time.Second,
	}, func(context.Context) (bool, error) {
		gitRepo, err := gitRepositoryRead(ctx, clients, "", *repoName, projectID.String())
		if err != nil {
			return false, fmt.Errorf("Retrieving repository: %+v", err)
		}
		return converter.ToString(gitRepo.DefaultBranch, "") != "", nil
	})
	if err != nil {
		return retry.Wrapf(err, "Retrieving expected branch for repository [%s]", *repoName)
	}
	return nil
}

// waitForRef polls until the repository holds the given ref.
func waitForRef(ctx context.Context, clients *client.AggregatedClient, repoID string, ref string, timeout time.Duration) error {
	err := retry.Until(ctx, retry.Options{
		What:    fmt.Sprintf("ref %s in repository %s", ref, repoID),
		Timeout: timeout,
		Delay:   time.Second,
	}, func(context.Context) (bool, error) {
		found, err := checkRepositoryBranchExists(ctx, clients, repoID, ref)
		return found != nil, err
	})
	if err != nil {
		return retry.Wrapf(err, "Waiting for ref %s in repository %s", ref, repoID)
	}
	return nil
}

// initializeGitRepository pushes an initial README commit to a newly created repo.
func initializeGitRepository(ctx context.Context, clients *client.AggregatedClient, repo *git.GitRepository, defaultBranch *string) error {
	branchName := converter.ToString(defaultBranch, "")
	if strings.EqualFold(branchName, "") {
		branchName = "refs/heads/master"
	}
	args := git.CreatePushArgs{
		RepositoryId: repo.Name,
		Project:      repo.Project.Name,
		Push: &git.GitPush{
			RefUpdates: &[]git.GitRefUpdate{
				{
					Name:        converter.String(branchName),
					OldObjectId: converter.String("0000000000000000000000000000000000000000"),
				},
			},
			Commits: &[]git.GitCommitRef{
				{
					Comment: converter.String("Initial commit."),
					Changes: &[]interface{}{
						git.Change{
							ChangeType: &git.VersionControlChangeTypeValues.Add,
							Item: git.GitItem{
								Path: converter.String("/README.md"),
							},
							NewContent: &git.ItemContent{
								ContentType: &git.ItemContentTypeValues.RawText,
								Content:     repo.Project.Name,
							},
						},
					},
				},
			},
		},
	}
	_, err := clients.GitReposClient.CreatePush(ctx, args)
	return err
}

// updateIsDisabledGitRepository sets the isDisabled flag on a repository.
func updateIsDisabledGitRepository(ctx context.Context, clients *client.AggregatedClient, repoID string, projectID string, isDisabled bool) (*git.GitRepository, error) {
	id, err := uuid.Parse(repoID)
	if err != nil {
		return nil, fmt.Errorf("invalid repositoryId UUID: %s", repoID)
	}
	repo, err := clients.GitReposClient.UpdateRepository(
		ctx,
		git.UpdateRepositoryArgs{
			NewRepositoryInfo: &git.GitRepository{IsDisabled: converter.Bool(isDisabled)},
			RepositoryId:      &id,
			Project:           converter.String(projectID),
		},
	)
	if err != nil {
		return nil, fmt.Errorf("updating isDisabled on repository: %+v", err)
	}
	return repo, nil
}

// gitRepositoryRead looks up a repository by ID or name, including its fork parent.
// If the repository is disabled (returns 404 from the GET endpoint) it falls
// back to listing all repos (including hidden) and searching by ID/name.
func gitRepositoryRead(ctx context.Context, clients *client.AggregatedClient, repoID string, repoName string, projectID string) (*git.GitRepository, error) {
	identifier := repoID
	if strings.EqualFold(identifier, "") {
		identifier = repoName
	}

	repo, err := clients.GitReposClient.GetRepositoryWithParent(ctx, git.GetRepositoryWithParentArgs{
		RepositoryId:  converter.String(identifier),
		IncludeParent: converter.Bool(true),
		Project:       converter.String(projectID),
	})

	// Disabled repositories cannot be obtained through the normal GET endpoint.
	if utils.ResponseWasNotFound(err) {
		var allRepo *[]git.GitRepository
		allRepo, err = clients.GitReposClient.GetRepositories(ctx, git.GetRepositoriesArgs{
			Project:       converter.String(projectID),
			IncludeHidden: converter.Bool(true),
		})
		if err != nil {
			return nil, err
		}
		for _, gitRepo := range *allRepo {
			if strings.EqualFold(gitRepo.Id.String(), identifier) ||
				strings.EqualFold(*gitRepo.Name, identifier) {
				repo = &gitRepo
				break
			}
		}
	}
	if err != nil {
		return nil, err
	}
	return repo, nil
}

// ---------------------------------------------------------------------------
// Data-source helpers (used by framework git_repositories + git_repository data sources)
// ---------------------------------------------------------------------------

// getGitRepositoriesByNameAndProject returns repositories filtered by optional name inside a project.
// When both name and projectID are non-empty and includeAllURLs is false it uses gitRepositoryRead
// for an exact lookup; otherwise it lists repositories (respecting includeHidden and includeAllURLs)
// and filters by name case-insensitively. The single-repository route has no includeAllUrls input, so
// asking for all URLs takes the list route; a lookup by name and project still finds a disabled
// repository there because hidden ones are then included, as the exact lookup's fallback does.
func getGitRepositoriesByNameAndProject(ctx context.Context, clients *client.AggregatedClient, name string, projectID string, includeHidden bool, includeAllURLs bool) (*[]git.GitRepository, error) {
	if name != "" && projectID != "" && !includeAllURLs {
		repo, err := gitRepositoryRead(ctx, clients, "", name, projectID)
		if err != nil {
			return nil, err
		}
		if repo == nil {
			return nil, nil
		}
		return &[]git.GitRepository{*repo}, nil
	}

	if name != "" && projectID != "" {
		includeHidden = true
	}
	repos, err := clients.GitReposClient.GetRepositories(ctx, git.GetRepositoriesArgs{
		Project:        converter.String(projectID),
		IncludeHidden:  converter.Bool(includeHidden),
		IncludeAllUrls: converter.Bool(includeAllURLs),
	})
	if err != nil {
		return nil, err
	}
	if repos == nil || name == "" {
		return repos, nil
	}
	matches := []git.GitRepository{}
	for _, repo := range *repos {
		if repo.Name != nil && strings.EqualFold(*repo.Name, name) {
			matches = append(matches, repo)
		}
	}
	return &matches, nil
}

// ---------------------------------------------------------------------------
// File resource helpers (used by framework git_repository_file resource+datasource)
// ---------------------------------------------------------------------------

// shortBranchName removes the refs/heads/ prefix that some API endpoints require.
func shortBranchName(branch string) string {
	return strings.TrimPrefix(branch, "refs/heads/")
}

// splitRepoFilePath splits a resource ID into repository ID and file path components.
func splitRepoFilePath(path string) (string, string) {
	parts := strings.Split(path, "/")
	return parts[0], strings.Join(parts[1:], "/")
}

// checkRepositoryBranchExists returns the GitRef for the given branch, or nil if it does not exist.
func checkRepositoryBranchExists(ctx context.Context, c *client.AggregatedClient, repoId, branch string) (*git.GitRef, error) {
	branchName := shortBranchName(branch)
	resp, err := c.GitReposClient.GetRefs(ctx, git.GetRefsArgs{
		RepositoryId: &repoId,
		Filter:       converter.String("heads/" + branchName),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get repository branch %q: %+v", branch, err)
	}
	if resp != nil {
		for _, ref := range resp.Value {
			if strings.EqualFold(branchName, shortBranchName(*ref.Name)) {
				return &ref, nil
			}
		}
	}
	return nil, nil
}

// checkRepositoryFileExists returns an error if the file does not exist in the repository.
func checkRepositoryFileExists(ctx context.Context, c *client.AggregatedClient, repoId, file, branch string) error {
	_, err := c.GitReposClient.GetItem(ctx, git.GetItemArgs{
		RepositoryId: &repoId,
		Path:         &file,
		VersionDescriptor: &git.GitVersionDescriptor{
			Version: converter.String(shortBranchName(branch)),
		},
	})
	return err
}

// shortTagName removes the refs/tags/ prefix.
func shortTagName(tag string) string {
	return strings.TrimPrefix(tag, "refs/tags/")
}

// updateGitRepository updates repository metadata (name, default branch, etc.).
func updateGitRepository(ctx context.Context, clients *client.AggregatedClient, repository *git.GitRepository, project fmt.Stringer) (*git.GitRepository, error) {
	return clients.GitReposClient.UpdateRepository(
		ctx,
		git.UpdateRepositoryArgs{
			NewRepositoryInfo: repository,
			RepositoryId:      repository.Id,
			Project:           converter.String(project.String()),
		},
	)
}
