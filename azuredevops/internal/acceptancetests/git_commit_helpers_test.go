//go:build all || data_git_commit || data_git_commit_changes || data_git_commit_statuses

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// gitCommitAccClient builds an AggregatedClient from the AZDO env vars for read-back checks.
func gitCommitAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// checkGitCommitRepositoryGone asserts every repository the test created is gone from the service.
func checkGitCommitRepositoryGone(s *terraform.State) error {
	clients, err := gitCommitAccClient()
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_git_repository" {
			continue
		}
		id := res.Primary.ID
		if err := testutils.EventuallyGone(func() error {
			repo, getErr := clients.GitReposClient.GetRepository(context.Background(), git.GetRepositoryArgs{RepositoryId: converter.String(id)})
			if getErr != nil {
				return nil
			}
			if repo != nil && repo.Id != nil {
				return fmt.Errorf("repository %s still exists", id)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// gitCommitIDHasRepositoryPrefix accepts the data source id shape `<repository id>/<commit id>`.
func gitCommitIDHasRepositoryPrefix(value string) error {
	repositoryID, commitID, found := strings.Cut(value, "/")
	if !found || repositoryID == "" || commitID == "" {
		return fmt.Errorf("id %q is not <repository id>/<commit id>", value)
	}
	return nil
}
