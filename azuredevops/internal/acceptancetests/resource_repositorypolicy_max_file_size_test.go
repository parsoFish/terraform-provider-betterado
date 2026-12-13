//go:build (all || resource_repository_policy_max_file_size) && !exclude_resource_repository_policy_max_file_size

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccRepositoryPolicyFileSize(t *testing.T) {
	testutils.RunTestsInSequence(t, map[string]map[string]func(t *testing.T){
		"RepositoryPolicies": {
			"basic":  testAccRepoPolicyFileSizeBasic,
			"update": testAccRepoPolicyFileSizeUpdate,
		},
		"ProjectPolicies": {
			"basic":  testAccProjectPolicyFileSizeBasic,
			"update": testAccProjectPolicyFileSizeUpdate,
		},
	})
}

func testAccRepoPolicyFileSizeBasic(t *testing.T) {
	testutils.LockSharedObjects(t)
	projectID := SharedFixtureProjectID(t)
	fileSizeTfNode := "betterado_repository_policy_max_file_size.test"
	repoName := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyMaxFileSizeDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRepoPolicyFileSizeBasic(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(fileSizeTfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(fileSizeTfNode, "max_file_size", "1"),
				),
			}, {
				ResourceName:      fileSizeTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(fileSizeTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccRepoPolicyFileSizeUpdate(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	fileSizeTfNode := "betterado_repository_policy_max_file_size.test"
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyMaxFileSizeDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRepoPolicyFileSizeBasic(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(fileSizeTfNode, "enabled", "true"),
				),
			}, {
				Config: hclRepoPolicyFileSizeUpdate(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(fileSizeTfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(fileSizeTfNode, "max_file_size", "2"),
				),
			}, {
				ResourceName:      fileSizeTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(fileSizeTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccProjectPolicyFileSizeBasic(t *testing.T) {
	testutils.LockSharedObjects(t)
	projectName := testutils.GenerateResourceName()
	fileSizeTfNode := "betterado_repository_policy_max_file_size.test"
	repoName := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyMaxFileSizeDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProjectPolicyFileSizeBasic(projectName, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(fileSizeTfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(fileSizeTfNode, "max_file_size", "1"),
				),
			}, {
				ResourceName:      fileSizeTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(fileSizeTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccProjectPolicyFileSizeUpdate(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	fileSizeTfNode := "betterado_repository_policy_max_file_size.test"
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyMaxFileSizeDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProjectPolicyFileSizeBasic(projectName, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(fileSizeTfNode, "enabled", "true"),
				),
			}, {
				Config: hclProjectPolicyFileSizeUpdate(projectName, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(fileSizeTfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(fileSizeTfNode, "max_file_size", "2"),
				),
			}, {
				ResourceName:      fileSizeTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(fileSizeTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func hclPolicyFileSizeResourceTemplate(projectID string, repoName string) string {
	return fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = %[1]q
  name       = "%[2]s"
  initialization {
    init_type = "Clean"
  }
}
`, projectID, repoName)
}

func hclRepoPolicyFileSizeBasic(projectID string, repoName string) string {
	repoBlock := hclPolicyFileSizeResourceTemplate(projectID, repoName)
	return fmt.Sprintf(`
%s

resource "betterado_repository_policy_max_file_size" "test" {
  project_id     = %[2]q
  enabled        = true
  blocking       = true
  max_file_size  = 1
  repository_ids = [betterado_git_repository.test.id]
}`, repoBlock, projectID)
}

func hclRepoPolicyFileSizeUpdate(projectID string, repoName string) string {
	repoBlock := hclPolicyFileSizeResourceTemplate(projectID, repoName)
	return fmt.Sprintf(`
%s

resource "betterado_repository_policy_max_file_size" "test" {
  project_id     = %[2]q
  enabled        = true
  blocking       = true
  max_file_size  = 2
  repository_ids = [betterado_git_repository.test.id]
}`, repoBlock, projectID)
}

func hclProjectPolicyFileSizeBasic(projectName string, repoName string) string {
	repoBlock := hclProjectWidePolicyProjectAndRepo(projectName, repoName)
	return fmt.Sprintf(`
%s

resource "betterado_repository_policy_max_file_size" "test" {
  project_id    = betterado_project.test.id
  enabled       = true
  blocking      = true
  max_file_size = 1
  depends_on    = [betterado_git_repository.test]
}`, repoBlock)
}

func hclProjectPolicyFileSizeUpdate(projectName string, repoName string) string {
	repoBlock := hclProjectWidePolicyProjectAndRepo(projectName, repoName)
	return fmt.Sprintf(`
%s

resource "betterado_repository_policy_max_file_size" "test" {
  project_id    = betterado_project.test.id
  enabled       = true
  blocking      = true
  max_file_size = 2
  depends_on    = [betterado_git_repository.test]
}`, repoBlock)
}

// TestAccRepositoryPolicyMaxFileSize_attributes sets every added attribute to a non-default
// value, then changes them: a size that is not one of the portal's seven (25 MiB) and one that is
// not a whole number of MiB (1.5), the uncompressed flag, and the enterprise flag.
func TestAccRepositoryPolicyMaxFileSize_attributes(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()
	node := "betterado_repository_policy_max_file_size.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyMaxFileSizeDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRepoPolicyMaxFileSize(projectID, repoName, "25", true, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "max_file_size", "25"),
					resource.TestCheckResourceAttr(node, "use_uncompressed_size", "true"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					resource.TestCheckResourceAttr(node, "revision", "1"),
					resource.TestCheckResourceAttrSet(node, "created_by"),
					resource.TestCheckResourceAttrSet(node, "created_date"),
					checkRepoPolicyMaxFileSizeAgainstAPI(node, 26214400, true, false),
				),
			},
			{
				Config:             hclRepoPolicyMaxFileSize(projectID, repoName, "25", true, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclRepoPolicyMaxFileSize(projectID, repoName, "1.5", false, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "max_file_size", "1.5"),
					resource.TestCheckResourceAttr(node, "use_uncompressed_size", "false"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "true"),
					resource.TestCheckResourceAttr(node, "revision", "2"),
					resource.TestCheckResourceAttrSet(node, "created_by"),
					resource.TestCheckResourceAttrSet(node, "created_date"),
					checkRepoPolicyMaxFileSizeAgainstAPI(node, 1572864, false, true),
				),
			},
			{
				Config:             hclRepoPolicyMaxFileSize(projectID, repoName, "1.5", false, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// The enterprise flag is put back so the policy is an ordinary one when it is destroyed.
				Config: hclRepoPolicyMaxFileSize(projectID, repoName, "1.5", false, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					checkRepoPolicyMaxFileSizeAgainstAPI(node, 1572864, false, false),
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

// TestAccRepositoryPolicyMaxFileSize_rejectsNonPositive shows the validator speaks for the service:
// zero is refused before any request is sent.
func TestAccRepositoryPolicyMaxFileSize_rejectsNonPositive(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclRepoPolicyMaxFileSize(projectID, testutils.GenerateResourceName(), "0", false, false),
				ExpectError: regexp.MustCompile(`(?s)Invalid max_file_size.*greater than 0`),
				PlanOnly:    true,
			},
		},
	})
}
