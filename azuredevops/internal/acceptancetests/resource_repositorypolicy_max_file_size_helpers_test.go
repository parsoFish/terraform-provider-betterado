//go:build (all || resource_repository_policy_max_file_size || data_repository_policy_max_file_size) && !exclude_resource_repository_policy_max_file_size && !exclude_data_repository_policy_max_file_size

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

// checkRepoPolicyMaxFileSizeDestroyed fails while any file size policy of the
// state is still served by the API; the service can return a deleted object for
// a few seconds, so it looks until the object is gone.
func checkRepoPolicyMaxFileSizeDestroyed(s *terraform.State) error {
	clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_repository_policy_max_file_size" {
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
			return fmt.Errorf("max file size policy %d still exists in project %s", policyID, projectID)
		}); err != nil {
			return err
		}
	}
	return nil
}

// checkRepoPolicyMaxFileSizeAgainstAPI reads the configuration back from the
// API and compares the bytes, the uncompressed flag, the enterprise flag and the
// revision with what the state holds.
func checkRepoPolicyMaxFileSizeAgainstAPI(tfNode string, wantBytes int64, wantUncompressed, wantEnterprise bool) resource.TestCheckFunc {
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
		if got, _ := settings["maximumGitBlobSizeInBytes"].(float64); int64(got) != wantBytes {
			return fmt.Errorf("maximumGitBlobSizeInBytes: API %v, want %d", settings["maximumGitBlobSizeInBytes"], wantBytes)
		}
		if got, _ := settings["useUncompressedSize"].(bool); got != wantUncompressed {
			return fmt.Errorf("useUncompressedSize: API %v, want %t", settings["useUncompressedSize"], wantUncompressed)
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

func hclRepoPolicyMaxFileSizeRepo(projectID, repoName string) string {
	return fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = %[1]q
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}
`, projectID, repoName)
}

// hclRepoPolicyMaxFileSize renders a repository-scoped policy; size, uncompressed and
// enterprise are HCL literals.
func hclRepoPolicyMaxFileSize(projectID, repoName, size string, uncompressed, enterprise bool) string {
	return fmt.Sprintf(`
%[1]s

resource "betterado_repository_policy_max_file_size" "test" {
  project_id            = %[2]q
  enabled               = true
  blocking              = false
  max_file_size         = %[3]s
  use_uncompressed_size = %[4]t
  is_enterprise_managed = %[5]t
  repository_ids        = [betterado_git_repository.test.id]
}
`, hclRepoPolicyMaxFileSizeRepo(projectID, repoName), projectID, size, uncompressed, enterprise)
}
