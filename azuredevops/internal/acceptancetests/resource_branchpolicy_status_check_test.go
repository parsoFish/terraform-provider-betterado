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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// statusCheckEnterpriseEnv names the opt-in variable for the is_enterprise_managed test: setting it
// asserts the PAT identity holds the Manage Enterprise Policies permission in the shared project.
const statusCheckEnterpriseEnv = "AZDO_TEST_ENTERPRISE_POLICY"

// statusCheckFetchPolicy reads one status check policy configuration straight from the API.
func statusCheckFetchPolicy(projectID, id string) (*policy.PolicyConfiguration, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, err
	}
	policyID, err := strconv.Atoi(id)
	if err != nil {
		return nil, fmt.Errorf("policy id %q is not a number: %w", id, err)
	}
	return clients.PolicyClient.GetPolicyConfiguration(context.Background(), policy.GetPolicyConfigurationArgs{
		Project: converter.String(projectID), ConfigurationId: &policyID,
	})
}

// statusCheckCheckDestroy asserts, with retries, that every status check policy of the state is gone.
func statusCheckCheckDestroy(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_branch_policy_status_check" {
			continue
		}
		projectID, id := res.Primary.Attributes["project_id"], res.Primary.ID
		err := testutils.EventuallyGone(func() error {
			pc, getErr := statusCheckFetchPolicy(projectID, id)
			if utils.ResponseWasNotFound(getErr) || (getErr == nil && pc != nil && pc.IsDeleted != nil && *pc.IsDeleted) {
				return nil
			}
			if getErr != nil {
				return getErr
			}
			return fmt.Errorf("status check policy %s is still served after destroy", id)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// statusCheckCheckAgainstAPI asserts the state's envelope attributes equal what the API serves and
// records the response as live evidence.
func statusCheckCheckAgainstAPI(tfNode string, wantEnterprise bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not in state", tfNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		pc, err := statusCheckFetchPolicy(projectID, res.Primary.ID)
		if err != nil {
			return err
		}
		if pc.Revision == nil || pc.CreatedBy == nil || pc.CreatedBy.DisplayName == nil || pc.CreatedDate == nil {
			return fmt.Errorf("the API returned an incomplete envelope: %+v", pc)
		}
		if got := res.Primary.Attributes["revision"]; got != strconv.Itoa(*pc.Revision) {
			return fmt.Errorf("revision: state %s, API %d", got, *pc.Revision)
		}
		if got := res.Primary.Attributes["created_by"]; got != *pc.CreatedBy.DisplayName {
			return fmt.Errorf("created_by: state %q, API %q", got, *pc.CreatedBy.DisplayName)
		}
		if got := res.Primary.Attributes["is_enterprise_managed"]; got != strconv.FormatBool(wantEnterprise) {
			return fmt.Errorf("is_enterprise_managed: state %s, want %t", got, wantEnterprise)
		}
		if pc.IsEnterpriseManaged != nil && *pc.IsEnterpriseManaged != wantEnterprise {
			return fmt.Errorf("is_enterprise_managed: API %t, want %t", *pc.IsEnterpriseManaged, wantEnterprise)
		}
		url := fmt.Sprintf("%s/%s/_apis/policy/configurations/%s?api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, res.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-branch-policy-status-check", url, pc)
		return nil
	}
}

// TestAccBranchPolicyStatusCheck_envelope covers revision, created_by, created_date,
// is_enterprise_managed and the Exact default of scope.match_type.
func TestAccBranchPolicyStatusCheck_envelope(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	node := "betterado_branch_policy_status_check.p"
	repoName := testutils.GenerateResourceName()
	firstRevision := ""

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             statusCheckCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: hclBranchPolicyStatusCheckResourceEnvelope(projectID, repoName, "first", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					resource.TestCheckResourceAttr(node, "settings.0.scope.0.match_type", "Exact"),
					resource.TestCheckResourceAttrSet(node, "revision"),
					resource.TestCheckResourceAttrSet(node, "created_by"),
					resource.TestMatchResourceAttr(node, "created_date", regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T`)),
					statusCheckCheckAgainstAPI(node, false),
					func(s *terraform.State) error {
						firstRevision = s.RootModule().Resources[node].Primary.Attributes["revision"]
						return nil
					},
				),
			}, {
				Config:             hclBranchPolicyStatusCheckResourceEnvelope(projectID, repoName, "first", false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			}, {
				Config: hclBranchPolicyStatusCheckResourceEnvelope(projectID, repoName, "second", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "settings.0.name", "second"),
					statusCheckCheckAgainstAPI(node, false),
					func(s *terraform.State) error {
						got := s.RootModule().Resources[node].Primary.Attributes["revision"]
						before, errBefore := strconv.Atoi(firstRevision)
						after, errAfter := strconv.Atoi(got)
						if errBefore != nil || errAfter != nil || after <= before {
							return fmt.Errorf("revision did not increase on update: %q -> %q", firstRevision, got)
						}
						return nil
					},
				),
			}, {
				ResourceName:      node,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(node),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccBranchPolicyStatusCheck_enterpriseManaged sets is_enterprise_managed to its non-default
// value. It needs the Manage Enterprise Policies permission, so it runs only on an opt-in.
func TestAccBranchPolicyStatusCheck_enterpriseManaged(t *testing.T) {
	if os.Getenv(statusCheckEnterpriseEnv) == "" {
		t.Skipf("%s not set: needs the Manage Enterprise Policies permission", statusCheckEnterpriseEnv)
	}
	projectID := SharedFixtureProjectID(t)
	node := "betterado_branch_policy_status_check.p"
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             statusCheckCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: hclBranchPolicyStatusCheckResourceEnvelope(projectID, repoName, "managed", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "true"),
					statusCheckCheckAgainstAPI(node, true),
				),
			}, {
				Config:             hclBranchPolicyStatusCheckResourceEnvelope(projectID, repoName, "managed", true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			}, {
				Config: hclBranchPolicyStatusCheckResourceEnvelope(projectID, repoName, "managed", false),
				Check:  resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
			}, {
				ResourceName:      node,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(node),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccBranchPolicyStatusCheck_invalidConfig checks that the validators reject what the API rejects
// and that an absent settings block is an error, not a provider panic.
func TestAccBranchPolicyStatusCheck_invalidConfig(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclBranchPolicyStatusCheckResourceMatchType(projectID, repoName, "Regex"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)match_type.*(Exact|Prefix|DefaultBranch)`),
			}, {
				Config:      hclBranchPolicyStatusCheckResourceNoSettings(projectID),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?si)settings`),
			},
		},
	})
}

func TestAccBranchPolicyStatusCheck_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	statusCheckTfNode := "betterado_branch_policy_status_check.p"
	repoName := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBranchPolicyStatusCheckResourceBasic(projectID, repoName, "update"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(statusCheckTfNode, "settings.0.name", "update"),
				),
			}, {
				ResourceName:      statusCheckTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(statusCheckTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccBranchPolicyStatusCheck_complete(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	statusCheckTfNode := "betterado_branch_policy_status_check.p"
	repoName := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBranchPolicyStatusCheckResourceComplete(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(statusCheckTfNode, "settings.0.author_id"),
					resource.TestCheckResourceAttr(statusCheckTfNode, "settings.0.name", "Release"),
					resource.TestCheckResourceAttr(statusCheckTfNode, "settings.0.invalidate_on_update", "true"),
					resource.TestCheckResourceAttr(statusCheckTfNode, "settings.0.applicability", "conditional"),
					resource.TestCheckResourceAttr(statusCheckTfNode, "settings.0.display_name", "PreCheck"),
				),
			}, {
				ResourceName:      statusCheckTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(statusCheckTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccBranchPolicyStatusCheckUpdate(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	statusCheckTfNode := "betterado_branch_policy_status_check.p"
	repoName := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBranchPolicyStatusCheckResourceBasic(projectID, repoName, "update"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(statusCheckTfNode, "settings.0.name", "update"),
				),
			}, {
				Config: hclBranchPolicyStatusCheckResourceUpdate(projectID, repoName, "releaseCheck", true, "conditional", "updateName"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(statusCheckTfNode, "settings.0.author_id"),
					resource.TestCheckResourceAttr(statusCheckTfNode, "settings.0.name", "releaseCheck"),
					resource.TestCheckResourceAttr(statusCheckTfNode, "settings.0.invalidate_on_update", "true"),
					resource.TestCheckResourceAttr(statusCheckTfNode, "settings.0.applicability", "conditional"),
					resource.TestCheckResourceAttr(statusCheckTfNode, "settings.0.display_name", "updateName"),
				),
			}, {
				ResourceName:      statusCheckTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(statusCheckTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func hclBranchPolicyStatusCheckResourceTemplate(projectID string, repoName string) string {
	return fmt.Sprintf(`
resource "betterado_git_repository" "r" {
  project_id = %[1]q
  name       = "%[2]s"
  initialization {
    init_type = "Clean"
  }
}
`, projectID, repoName)
}

func hclBranchPolicyStatusCheckResourceBasic(projectID string, repoName string, statusName string) string {
	projectAndRepo := hclBranchPolicyStatusCheckResourceTemplate(projectID, repoName)
	statusCheck := fmt.Sprintf(`
resource "betterado_branch_policy_status_check" "p" {
  project_id = %[2]q

  enabled  = true
  blocking = true

  settings {
    name = "%[1]s"
    scope {
      repository_id  = betterado_git_repository.r.id
      repository_ref = betterado_git_repository.r.default_branch
      match_type     = "Exact"
    }
  }
}
`, statusName, projectID)

	return fmt.Sprintf(`%s %s`, projectAndRepo, statusCheck)
}

func hclBranchPolicyStatusCheckResourceComplete(projectID string, repoName string) string {
	return fmt.Sprintf(
		`%s %s`,
		hclBranchPolicyStatusCheckResourceTemplate(projectID, repoName),
		fmt.Sprintf(`
data "betterado_group" "author" {
  project_id = %[1]q
  name       = "Project Administrators"
}

resource "betterado_branch_policy_status_check" "p" {
  project_id = %[1]q

  enabled  = true
  blocking = true

  settings {
    name                 = "Release"
    author_id            = data.betterado_group.author.origin_id
    invalidate_on_update = true
    applicability        = "conditional"
    display_name         = "PreCheck"
    filename_patterns    = ["*.go", "**.ts"]

    scope {
      repository_id  = betterado_git_repository.r.id
      repository_ref = betterado_git_repository.r.default_branch
      match_type     = "Exact"
    }
  }
}
`, projectID),
	)
}

func hclBranchPolicyStatusCheckResourceUpdate(projectID string, repoName string,
	statusName string, invalid bool, applicability string, displayName string,
) string {
	statusCheck := fmt.Sprintf(`
data "betterado_group" "group" {
  project_id = %[6]q
  name       = "Project Administrators"
}

resource "betterado_branch_policy_status_check" "p" {
  project_id = %[6]q

  enabled  = true
  blocking = true

  settings {
    name                 = "%[1]s"
    author_id            = data.betterado_group.group.origin_id
    invalidate_on_update = %[2]t
    applicability        = "%[3]s"
    display_name         = "%[4]s"
    filename_patterns    = ["*.go", "**.ts"]

    scope {
      repository_id  = betterado_git_repository.r.id
      repository_ref = betterado_git_repository.r.default_branch
      match_type     = "Exact"
    }
  }
}
`, statusName, invalid, applicability, displayName, repoName, projectID)

	return fmt.Sprintf(
		`%s %s`,
		hclBranchPolicyStatusCheckResourceTemplate(projectID, repoName),
		statusCheck,
	)
}

func hclBranchPolicyStatusCheckResourceEnvelope(projectID string, repoName string, statusName string, enterprise bool) string {
	return fmt.Sprintf(`%[4]s
resource "betterado_branch_policy_status_check" "p" {
  project_id            = %[3]q
  enabled               = true
  blocking              = true
  is_enterprise_managed = %[2]t

  settings {
    name = "%[1]s"
    scope {
      repository_id  = betterado_git_repository.r.id
      repository_ref = betterado_git_repository.r.default_branch
    }
  }
}
`, statusName, enterprise, projectID, hclBranchPolicyStatusCheckResourceTemplate(projectID, repoName))
}

func hclBranchPolicyStatusCheckResourceMatchType(projectID string, repoName string, matchType string) string {
	return fmt.Sprintf(`%[4]s
resource "betterado_branch_policy_status_check" "p" {
  project_id = %[3]q

  settings {
    name = "check"
    scope {
      repository_id  = betterado_git_repository.r.id
      repository_ref = betterado_git_repository.r.default_branch
      match_type     = "%[2]s"
    }
  }
}
`, "", matchType, projectID, hclBranchPolicyStatusCheckResourceTemplate(projectID, repoName))
}

func hclBranchPolicyStatusCheckResourceNoSettings(projectID string) string {
	return fmt.Sprintf(`
resource "betterado_branch_policy_status_check" "p" {
  project_id = %[1]q
}
`, projectID)
}
