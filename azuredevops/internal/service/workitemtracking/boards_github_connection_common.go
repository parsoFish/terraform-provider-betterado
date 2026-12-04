package workitemtracking

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Operation types of the repository batch request of a Boards GitHub connection.
const (
	boardsGithubOperationAdd    = "add"
	boardsGithubOperationRemove = "remove"
)

// boardsGithubRepoURLRegexp accepts the web URL of a repository.
var boardsGithubRepoURLRegexp = regexp.MustCompile(`^https://\S+$`)

// boardsGithubRepoClient is the part of the work item tracking client the repository calls need.
type boardsGithubRepoClient interface {
	GetGithubConnectionRepositories(context.Context, workitemtracking.GetGithubConnectionRepositoriesArgs) (*[]workitemtracking.GitHubConnectionRepoModel, error)
	UpdateGithubConnectionRepos(context.Context, workitemtracking.UpdateGithubConnectionReposArgs) (*[]workitemtracking.GitHubConnectionRepoModel, error)
}

// boardsGithubConnectionGoneTypeKey is the type key of the 500 answer for a connection that does not exist (it is not a 404).
const boardsGithubConnectionGoneTypeKey = "GitHubBoardsConnectionDoesNotExistException"

// boardsGithubConnectionGone reports whether the error says the connection does not exist.
func boardsGithubConnectionGone(err error) bool {
	return utils.ResponseWasNotFound(err) || utils.ResponseWasTypeKey(err, boardsGithubConnectionGoneTypeKey)
}

// boardsGithubRepoKey is the form in which two spellings of one repository URL compare equal.
func boardsGithubRepoKey(url string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(url), "/"))
}

// boardsGithubListRepos returns the repositories attached to the connection.
func boardsGithubListRepos(ctx context.Context, c boardsGithubRepoClient, project string, connectionID uuid.UUID) ([]workitemtracking.GitHubConnectionRepoModel, error) {
	repos, err := c.GetGithubConnectionRepositories(ctx, workitemtracking.GetGithubConnectionRepositoriesArgs{
		Project:      &project,
		ConnectionId: &connectionID,
	})
	if err != nil {
		return nil, err
	}
	if repos == nil {
		return nil, nil
	}
	return *repos, nil
}

// boardsGithubApplyRepos attaches (add) or detaches (remove) the repositories.
// It fails when the service reports an error for any one of them.
func boardsGithubApplyRepos(ctx context.Context, c boardsGithubRepoClient, project string, connectionID uuid.UUID, operation string, urls []string) error {
	if len(urls) == 0 {
		return nil
	}
	models := make([]workitemtracking.GitHubConnectionRepoModel, 0, len(urls))
	for i := range urls {
		models = append(models, workitemtracking.GitHubConnectionRepoModel{GitHubRepositoryUrl: &urls[i]})
	}
	op := operation
	answer, err := c.UpdateGithubConnectionRepos(ctx, workitemtracking.UpdateGithubConnectionReposArgs{
		Project:      &project,
		ConnectionId: &connectionID,
		ReposOperationData: &workitemtracking.GitHubConnectionReposBatchRequest{
			OperationType:        &op,
			GitHubRepositoryUrls: &models,
		},
	})
	if err != nil {
		return fmt.Errorf("%s repositories %v: %w", operation, urls, err)
	}
	if answer == nil {
		return nil
	}
	var failures []string
	for _, repo := range *answer {
		if repo.ErrorMessage != nil && *repo.ErrorMessage != "" {
			url := ""
			if repo.GitHubRepositoryUrl != nil {
				url = *repo.GitHubRepositoryUrl
			}
			failures = append(failures, fmt.Sprintf("%s: %s", url, *repo.ErrorMessage))
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("the service refused to %s: %s", operation, strings.Join(failures, "; "))
	}
	return nil
}
