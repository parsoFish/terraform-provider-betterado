//go:build (all || resource_branch_policy_auto_reviewers || data_branch_policy_auto_reviewers) && !exclude_resource_branch_policy_auto_reviewers && !exclude_data_branch_policy_auto_reviewers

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

// checkAutoReviewersPolicyDestroyed fails while any auto-reviewers policy of the
// state is still served by the API; the service can return a deleted object for
// a few seconds, so it looks until the object is gone.
func checkAutoReviewersPolicyDestroyed(s *terraform.State) error {
	clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_branch_policy_auto_reviewers" {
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
			return fmt.Errorf("auto reviewers policy %d still exists in project %s", policyID, projectID)
		}); err != nil {
			return err
		}
	}
	return nil
}

// captureAutoReviewersPolicyEvidence performs a live API GET of the created
// policy configuration and records it as demo evidence. Best-effort: a failure
// to capture never fails the assertions of the test.
func captureAutoReviewersPolicyEvidence(tfNode string) resource.TestCheckFunc {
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
		_ = testutils.CaptureLiveEvidence("acceptance-resource-branch_policy_auto_reviewers", url, cfg)
		return nil
	}
}

// hclAutoReviewersGroupTemplate is the repository and group a group-reviewer
// policy needs (no user, so no entitlement is created in the organisation).
func hclAutoReviewersGroupTemplate(projectID, name string) string {
	return fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = %[1]q
  name       = "%[2]s"
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_group" "test" {
  scope        = %[1]q
  display_name = "%[2]s-group"
}
`, projectID, name)
}
