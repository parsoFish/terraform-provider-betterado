//go:build (all || resource_repository_policy_case_enforcement || data_repository_policy_case_enforcement) && !exclude_resource_repository_policy_case_enforcement && !exclude_data_repository_policy_case_enforcement

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strconv"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// caseEnforcementTestExemptUser is a well-formed identity id; the service does not check
// that it names a real identity.
const caseEnforcementTestExemptUser = "11111111-2222-3333-4444-555555555555"

const (
	caseEnforcementAttrsFirst = `
  enforce_consistent_case                = true
  is_enterprise_managed                  = false
  reject_dot_git                         = true
  revert_enabled                         = false
  strict_vote_mode                       = true
  repo_pull_request_as_draft_by_default  = true
  breadcrumb_days                        = 14
  allowed_fork_targets                   = 2
  copilot_review_effort_level            = 1
  gvfs_exempt_users                      = ["` + caseEnforcementTestExemptUser + `"]
  gvfs_allowed_version_ranges = [
    { min = "1.2.3.4", max = "5.6.7.8" },
  ]
`
	caseEnforcementAttrsSecond = `
  enforce_consistent_case               = false
  is_enterprise_managed                 = true
  reject_dot_git                        = false
  strict_vote_mode                      = true
  repo_pull_request_as_draft_by_default = true
  breadcrumb_days                       = 0
  allowed_fork_targets                  = 2
  gvfs_only                             = true
  gvfs_allowed_version_ranges = [
    { min = "1.0.0.0" },
    { max = "9.9.9.9" },
  ]
`
	caseEnforcementAttrsThird = `
  enforce_consistent_case = true
  is_enterprise_managed   = false
`
)

// checkRepoPolicyCaseEnforcementDestroyed fails while any case enforcement policy of the
// state is still served by the API; the service can return a deleted object for a few
// seconds, so it looks until the object is gone.
func checkRepoPolicyCaseEnforcementDestroyed(s *terraform.State) error {
	clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_repository_policy_case_enforcement" {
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
			return fmt.Errorf("case enforcement policy %d still exists in project %s", policyID, projectID)
		}); err != nil {
			return err
		}
	}
	return nil
}

// captureRepoPolicyCaseEnforcementEvidence performs a live GET of the created policy
// configuration and writes it to the live-evidence file. Best-effort: it never fails the test.
func captureRepoPolicyCaseEnforcementEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		cfg, err := getRepoPolicyCaseEnforcement(res.Primary.Attributes["project_id"], res.Primary.ID)
		if err != nil || cfg == nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/policy/configurations/%s?api-version=7.1",
			os.Getenv("AZDO_ORG_SERVICE_URL"), res.Primary.Attributes["project_id"], res.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-repository_policy_case_enforcement", url, cfg)
		return nil
	}
}

func getRepoPolicyCaseEnforcement(projectID, id string) (*policy.PolicyConfiguration, error) {
	policyID, err := strconv.Atoi(id)
	if err != nil {
		return nil, err
	}
	clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		return nil, err
	}
	return clients.PolicyClient.GetPolicyConfiguration(context.Background(), policy.GetPolicyConfigurationArgs{
		Project:         &projectID,
		ConfigurationId: &policyID,
	})
}

// checkRepoPolicyCaseEnforcementAgainstAPI reads the configuration back from the API and compares
// each wanted settings key (nil: the service holds null), the enterprise flag and the revision
// with what the state holds.
func checkRepoPolicyCaseEnforcementAgainstAPI(tfNode string, want map[string]interface{}, wantEnterprise bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not in state", tfNode)
		}
		cfg, err := getRepoPolicyCaseEnforcement(res.Primary.Attributes["project_id"], res.Primary.ID)
		if err != nil {
			return err
		}
		settings, ok := cfg.Settings.(map[string]interface{})
		if !ok {
			return fmt.Errorf("policy %s settings are %T, want an object", res.Primary.ID, cfg.Settings)
		}
		for key, w := range want {
			if got := settings[key]; !reflect.DeepEqual(got, w) {
				return fmt.Errorf("settings.%s: API %#v, want %#v", key, got, w)
			}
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

// hclRepoPolicyCaseEnforcementAttrs renders a policy scoped to one new repository; attrs are
// the HCL attribute lines of the policy.
func hclRepoPolicyCaseEnforcementAttrs(projectID, repoName, attrs string) string {
	return fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = %[1]q
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_repository_policy_case_enforcement" "test" {
  project_id     = %[1]q
  enabled        = true
  blocking       = false
  repository_ids = [betterado_git_repository.test.id]
  %[3]s
}
`, projectID, repoName, attrs)
}
