//go:build (all || resource_repository_policy_max_path_length || data_repository_policy_max_path_length) && !exclude_resource_repository_policy_max_path_length && !exclude_data_repository_policy_max_path_length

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

// checkRepoPolicyMaxPathLengthDestroyed fails while any path length policy of the
// state is still served by the API; the service can return a deleted object for
// a few seconds, so it looks until the object is gone.
func checkRepoPolicyMaxPathLengthDestroyed(s *terraform.State) error {
	clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_repository_policy_max_path_length" {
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
			return fmt.Errorf("max path length policy %d still exists in project %s", policyID, projectID)
		}); err != nil {
			return err
		}
	}
	return nil
}

// checkRepoPolicyMaxPathLengthAgainstAPI reads the configuration back from the
// API and compares the length, the enterprise flag and the revision with what
// the state holds.
func checkRepoPolicyMaxPathLengthAgainstAPI(tfNode string, wantLength int64, wantEnterprise bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not in state", tfNode)
		}
		policyID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return err
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
		if err != nil {
			return err
		}
		cfg, err := clients.PolicyClient.GetPolicyConfiguration(context.Background(), policy.GetPolicyConfigurationArgs{
			Project:         &projectID,
			ConfigurationId: &policyID,
		})
		if err != nil {
			return err
		}
		settings, ok := cfg.Settings.(map[string]interface{})
		if !ok {
			return fmt.Errorf("policy %d settings are %T, want an object", policyID, cfg.Settings)
		}
		if got, _ := settings["maxPathLength"].(float64); int64(got) != wantLength {
			return fmt.Errorf("maxPathLength: API %v, want %d", settings["maxPathLength"], wantLength)
		}
		if cfg.IsEnterpriseManaged == nil || *cfg.IsEnterpriseManaged != wantEnterprise {
			return fmt.Errorf("isEnterpriseManaged: API %v, want %t", cfg.IsEnterpriseManaged, wantEnterprise)
		}
		if cfg.Revision == nil || strconv.Itoa(*cfg.Revision) != res.Primary.Attributes["revision"] {
			return fmt.Errorf("revision: API %v, state %s", cfg.Revision, res.Primary.Attributes["revision"])
		}
		return nil
	}
}

// captureRepoPolicyMaxPathLengthEvidence performs a live GET of the created
// configuration and records it. Best-effort: failure does not fail the test.
func captureRepoPolicyMaxPathLengthEvidence(tfNode string) resource.TestCheckFunc {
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
		_ = testutils.CaptureLiveEvidence("acceptance-resource-repository_policy_max_path_length", url, cfg)
		return nil
	}
}

func hclRepoPolicyMaxPathLength(projectID string, repoName string, length int, enterprise bool) string {
	return fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = %[1]q
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_repository_policy_max_path_length" "test" {
  project_id            = %[1]q
  enabled               = true
  blocking              = false
  max_path_length       = %[3]d
  is_enterprise_managed = %[4]t
  repository_ids        = [betterado_git_repository.test.id]
}
`, projectID, repoName, length, enterprise)
}
