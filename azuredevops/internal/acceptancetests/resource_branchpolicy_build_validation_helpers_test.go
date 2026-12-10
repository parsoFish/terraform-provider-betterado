//go:build (all || resource_branch_policy_build_validation || data_branch_policy_build_validation) && !exclude_resource_branch_policy_build_validation && !exclude_data_branch_policy_build_validation

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// checkBuildValidationPolicyDestroyed fails while any build validation policy of
// the state is still served by the API; the service can return a deleted object
// for a few seconds, so it looks until the object is gone.
func checkBuildValidationPolicyDestroyed(s *terraform.State) error {
	clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_branch_policy_build_validation" {
			continue
		}
		policyID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return err
		}
		projectID := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			cfg, err := clients.PolicyClient.GetPolicyConfiguration(context.Background(), policy.GetPolicyConfigurationArgs{
				Project:         &projectID,
				ConfigurationId: &policyID,
			})
			if utils.ResponseWasNotFound(err) || (err == nil && cfg != nil && cfg.IsDeleted != nil && *cfg.IsDeleted) {
				return nil
			}
			if err != nil {
				return err
			}
			return fmt.Errorf("build validation policy %d still exists in project %s", policyID, projectID)
		}); err != nil {
			return err
		}
	}
	return nil
}

// captureBuildValidationPolicyEvidence performs a live API GET of the created
// policy configuration and records it as demo evidence. Best-effort: a failure
// to capture never fails the test (always returns nil).
func captureBuildValidationPolicyEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		policyID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), orgURL)
		if err != nil {
			return nil
		}
		cfg, err := clients.PolicyClient.GetPolicyConfiguration(context.Background(), policy.GetPolicyConfigurationArgs{
			Project:         &projectID,
			ConfigurationId: &policyID,
		})
		if err != nil || cfg == nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/policy/configurations/%d?api-version=7.1", orgURL, projectID, policyID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-branch_policy_build_validation", url, cfg)
		return nil
	}
}

// hclBuildValidationTemplate is the repository and build definition a build
// validation policy points at.
func hclBuildValidationTemplate(projectID, name string) string {
	return fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = %[1]q
  name       = "%[2]s"
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_build_definition" "test" {
  project_id      = %[1]q
  name            = "%[2]s-build"
  agent_pool_name = "Azure Pipelines"
  path            = "\\"

  repository {
    repo_type   = "TfsGit"
    repo_id     = betterado_git_repository.test.id
    branch_name = "main"
    yml_path    = "path/to/yaml"
  }
}
`, projectID, name)
}
