//go:build (all || resource_repository_policy_reserved_names || data_repository_policy_reserved_names) && !exclude_resource_repository_policy_reserved_names && !exclude_data_repository_policy_reserved_names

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

// checkRepoPolicyReservedNamesDestroyed fails while any reserved names policy of the
// state is still served by the API; the service can return a deleted object for
// a few seconds, so it looks until the object is gone.
func checkRepoPolicyReservedNamesDestroyed(s *terraform.State) error {
	clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_repository_policy_reserved_names" {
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
			return fmt.Errorf("reserved names policy %d still exists in project %s", policyID, projectID)
		}); err != nil {
			return err
		}
	}
	return nil
}

// checkRepoPolicyReservedNamesAgainstAPIForRepo reads the configuration back from the
// API and compares the flags, the enterprise flag, the scope and the revision with what
// the state holds.
func checkRepoPolicyReservedNamesAgainstAPIForRepo(tfNode, repoNode string, wantEnabled, wantBlocking, wantEnterprise bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not in state", tfNode)
		}
		repo, ok := s.RootModule().Resources[repoNode]
		if !ok {
			return fmt.Errorf("resource %s not in state", repoNode)
		}
		wantRepoID := repo.Primary.ID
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
		if cfg.IsEnabled == nil || *cfg.IsEnabled != wantEnabled {
			return fmt.Errorf("isEnabled: API %v, want %t", cfg.IsEnabled, wantEnabled)
		}
		if cfg.IsBlocking == nil || *cfg.IsBlocking != wantBlocking {
			return fmt.Errorf("isBlocking: API %v, want %t", cfg.IsBlocking, wantBlocking)
		}
		settings, ok := cfg.Settings.(map[string]interface{})
		if !ok {
			return fmt.Errorf("policy %d settings are %T, want an object", policyID, cfg.Settings)
		}
		scopes, _ := settings["scope"].([]interface{})
		if len(scopes) != 1 {
			return fmt.Errorf("scope: API %v, want one repository", settings["scope"])
		}
		if scope, _ := scopes[0].(map[string]interface{}); scope["repositoryId"] != wantRepoID {
			return fmt.Errorf("scope repositoryId: API %v, want %s", scope["repositoryId"], wantRepoID)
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

// captureRepoPolicyReservedNamesEvidence performs a live GET of the created
// configuration and records it. Best-effort: failure does not fail the test.
func captureRepoPolicyReservedNamesEvidence(tfNode string) resource.TestCheckFunc {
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
		_ = testutils.CaptureLiveEvidence("acceptance-resource-repository_policy_reserved_names", url, cfg)
		return nil
	}
}

func hclRepoPolicyReservedNames(projectID string, repoName string, enabled, blocking, enterprise bool) string {
	return fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = %[1]q
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_repository_policy_reserved_names" "test" {
  project_id            = %[1]q
  enabled               = %[3]t
  blocking              = %[4]t
  is_enterprise_managed = %[5]t
  repository_ids        = [betterado_git_repository.test.id]
}
`, projectID, repoName, enabled, blocking, enterprise)
}
