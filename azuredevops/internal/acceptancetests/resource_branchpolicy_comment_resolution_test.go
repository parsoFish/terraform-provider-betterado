//go:build (all || resource_branch_policy_comment_resolution || data_branch_policy_comment_resolution) && !exclude_resource_branch_policy_comment_resolution && !exclude_data_branch_policy_comment_resolution

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

func TestAccBranchPolicyCommentResolution_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	resourceNode := "betterado_branch_policy_comment_resolution.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkCommentResolutionPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclCommentResolutionBasic(projectID, name, true, true, "Exact"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceNode, "id"),
					resource.TestCheckResourceAttr(resourceNode, "enabled", "true"),
					resource.TestCheckResourceAttr(resourceNode, "blocking", "true"),
					resource.TestCheckResourceAttr(resourceNode, "settings.0.scope.0.match_type", "Exact"),
					resource.TestCheckResourceAttr(resourceNode, "settings.0.scope.0.repository_ref", "refs/heads/release"),
					resource.TestCheckResourceAttr(resourceNode, "revision", "1"),
					resource.TestCheckResourceAttrSet(resourceNode, "created_by"),
					resource.TestMatchResourceAttr(resourceNode, "created_date", regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T`)),
					resource.TestCheckResourceAttr(resourceNode, "is_enterprise_managed", "false"),
					// Capture a real API GET of the live policy config as forge demo evidence.
					captureCommentResolutionPolicyEvidence(resourceNode),
				),
			}, {
				// Idempotency: the same config plans no change.
				Config:             hclCommentResolutionBasic(projectID, name, true, true, "Exact"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			}, {
				Config: hclCommentResolutionBasic(projectID, name, false, false, "Prefix"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceNode, "enabled", "false"),
					resource.TestCheckResourceAttr(resourceNode, "blocking", "false"),
					resource.TestCheckResourceAttr(resourceNode, "settings.0.scope.0.match_type", "Prefix"),
					resource.TestCheckResourceAttr(resourceNode, "revision", "2"),
					resource.TestCheckResourceAttr(resourceNode, "is_enterprise_managed", "false"),
				),
			}, {
				Config:             hclCommentResolutionBasic(projectID, name, false, false, "Prefix"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			}, {
				ResourceName:      resourceNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(resourceNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccBranchPolicyCommentResolution_defaultMatchType leaves match_type out:
// it defaults to Exact and reads back without drift.
func TestAccBranchPolicyCommentResolution_defaultMatchType(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	resourceNode := "betterado_branch_policy_comment_resolution.test"
	config := hclCommentResolutionTemplate(projectID, name) + fmt.Sprintf(`
resource "betterado_branch_policy_comment_resolution" "test" {
  project_id = %q
  settings {
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/release"
    }
  }
}`, projectID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkCommentResolutionPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceNode, "settings.0.scope.0.match_type", "Exact"),
					resource.TestCheckResourceAttr(resourceNode, "enabled", "true"),
					resource.TestCheckResourceAttr(resourceNode, "blocking", "true"),
				),
			}, {
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccBranchPolicyCommentResolution_validation: an omitted settings block and
// a match_type the service does not know are rejected at plan time.
func TestAccBranchPolicyCommentResolution_validation(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_branch_policy_comment_resolution" "test" {
  project_id = %q
}`, projectID),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)settings`),
			}, {
				Config:      hclCommentResolutionBasic(projectID, name, true, true, "Fuzzy"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)match_type.*(Exact|one of)`),
			},
		},
	})
}

// TestAccBranchPolicyCommentResolution_enterpriseManaged sets is_enterprise_managed
// to a non-default value, reads it back, then updates it and reads that back;
// the policy is removed by the test.
func TestAccBranchPolicyCommentResolution_enterpriseManaged(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	resourceNode := "betterado_branch_policy_comment_resolution.test"
	hcl := func(managed bool) string {
		return hclCommentResolutionTemplate(projectID, name) + fmt.Sprintf(`
resource "betterado_branch_policy_comment_resolution" "test" {
  project_id            = %q
  is_enterprise_managed = %t
  settings {
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/release"
      match_type     = "Exact"
    }
  }
}`, projectID, managed)
	}
	config := hcl(true)
	updated := hcl(false)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkCommentResolutionPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.TestCheckResourceAttr(resourceNode, "is_enterprise_managed", "true"),
			}, {
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			}, {
				// Update: the changed value is sent and read back.
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceNode, "is_enterprise_managed", "false"),
					resource.TestCheckResourceAttr(resourceNode, "revision", "2"),
				),
			}, {
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			}, {
				ResourceName:      resourceNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(resourceNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func hclCommentResolutionTemplate(projectID, name string) string {
	return fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = %[1]q
  name       = "%[2]s"
  initialization {
    init_type = "Clean"
  }
}
`, projectID, name)
}

func hclCommentResolutionBasic(projectID, name string, enabled, blocking bool, matchType string) string {
	return hclCommentResolutionTemplate(projectID, name) + fmt.Sprintf(`
resource "betterado_branch_policy_comment_resolution" "test" {
  project_id = %[1]q
  enabled    = %[2]t
  blocking   = %[3]t
  settings {
    scope {
      repository_id  = betterado_git_repository.test.id
      repository_ref = "refs/heads/release"
      match_type     = %[4]q
    }
  }
}`, projectID, enabled, blocking, matchType)
}

// checkCommentResolutionPolicyDestroyed fails while any comment requirements
// policy of the state is still served by the API; the service can return a
// deleted object for a few seconds, so it looks until the object is gone.
func checkCommentResolutionPolicyDestroyed(s *terraform.State) error {
	clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_branch_policy_comment_resolution" {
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
			return fmt.Errorf("comment requirements policy %d still exists in project %s", policyID, projectID)
		}); err != nil {
			return err
		}
	}
	return nil
}

// captureCommentResolutionPolicyEvidence records the live GET of the policy
// configuration; best effort, it never fails the real assertion.
func captureCommentResolutionPolicyEvidence(tfNode string) resource.TestCheckFunc {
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
		clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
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
		url := fmt.Sprintf("%s/%s/_apis/policy/configurations/%d?api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, policyID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-branch-policy-comment-resolution", url, cfg)
		return nil
	}
}
