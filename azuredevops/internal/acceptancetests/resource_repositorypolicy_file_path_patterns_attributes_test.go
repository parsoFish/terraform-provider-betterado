//go:build (all || resource_repository_policy_file_path_pattern || data_repository_policy_file_path_pattern) && !exclude_resource_repository_policy_file_path_pattern && !exclude_data_repository_policy_file_path_pattern

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// checkRepoPolicyFilePathPatternsDestroyed fails while any file path pattern policy of
// the state is still served by the API; the service can return a deleted object
// for a few seconds, so it looks until the object is gone.
func checkRepoPolicyFilePathPatternsDestroyed(s *terraform.State) error {
	clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_repository_policy_file_path_pattern" {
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
			return fmt.Errorf("file path pattern policy %d still exists in project %s", policyID, projectID)
		}); err != nil {
			return err
		}
	}
	return nil
}

// checkRepoPolicyFilePathPatternsAgainstAPI reads the configuration back from the
// API and compares the filename patterns, the enterprise flag and the revision with what
// the state holds. With captureEvidence it also records the live response once.
func checkRepoPolicyFilePathPatternsAgainstAPI(tfNode string, wantPatterns []string, wantEnterprise, captureEvidence bool) resource.TestCheckFunc {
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
		if captureEvidence {
			url := fmt.Sprintf("%s/%s/_apis/policy/configurations/%d?api-version=7.1", os.Getenv("AZDO_ORG_SERVICE_URL"), projectID, policyID)
			_ = testutils.CaptureLiveEvidence("acceptance-resource-repository_policy_file_path_pattern", url, cfg)
		}
		settings, ok := cfg.Settings.(map[string]interface{})
		if !ok {
			return fmt.Errorf("policy %d settings are %T, want an object", policyID, cfg.Settings)
		}
		got, _ := settings["filenamePatterns"].([]interface{})
		if len(got) != len(wantPatterns) {
			return fmt.Errorf("filenamePatterns: API %v, want %v", got, wantPatterns)
		}
		for i, w := range wantPatterns {
			if g, _ := got[i].(string); g != w {
				return fmt.Errorf("filenamePatterns[%d]: API %v, want %s", i, got[i], w)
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

func hclRepoPolicyFilePathPatternsAttrs(projectID, repoName, patterns string, enterprise bool) string {
	return fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = %[1]q
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_repository_policy_file_path_pattern" "test" {
  project_id            = %[1]q
  enabled               = true
  blocking              = false
  filepath_patterns     = %[3]s
  is_enterprise_managed = %[4]t
  repository_ids        = [betterado_git_repository.test.id]
}
`, projectID, repoName, patterns, enterprise)
}

// TestAccRepositoryPolicyFilePathPatterns_attributes sets the enterprise flag to a
// non-default value, asserts it and the computed envelope fields against the API, then
// changes the filename patterns and the flag.
func TestAccRepositoryPolicyFilePathPatterns_attributes(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()
	node := "betterado_repository_policy_file_path_pattern.test"
	one := `["*.exe"]`
	two := `["*.exe", "/secrets/*"]`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyFilePathPatternsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRepoPolicyFilePathPatternsAttrs(projectID, repoName, one, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "true"),
					resource.TestCheckResourceAttr(node, "revision", "1"),
					resource.TestCheckResourceAttrSet(node, "created_by"),
					resource.TestCheckResourceAttrSet(node, "created_date"),
					checkRepoPolicyFilePathPatternsAgainstAPI(node, []string{"*.exe"}, true, true),
				),
			},
			{
				Config:             hclRepoPolicyFilePathPatternsAttrs(projectID, repoName, one, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclRepoPolicyFilePathPatternsAttrs(projectID, repoName, two, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "filepath_patterns.#", "2"),
					resource.TestCheckResourceAttr(node, "revision", "2"),
					resource.TestCheckResourceAttrSet(node, "created_by"),
					resource.TestCheckResourceAttrSet(node, "created_date"),
					checkRepoPolicyFilePathPatternsAgainstAPI(node, []string{"*.exe", "/secrets/*"}, true, false),
				),
			},
			{
				Config:             hclRepoPolicyFilePathPatternsAttrs(projectID, repoName, two, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// The enterprise flag is put back so the policy is an ordinary one when it is destroyed.
				Config: hclRepoPolicyFilePathPatternsAttrs(projectID, repoName, two, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					resource.TestCheckResourceAttr(node, "revision", "3"),
					checkRepoPolicyFilePathPatternsAgainstAPI(node, []string{"*.exe", "/secrets/*"}, false, false),
				),
			},
			{
				ResourceName:      node,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(node),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}
