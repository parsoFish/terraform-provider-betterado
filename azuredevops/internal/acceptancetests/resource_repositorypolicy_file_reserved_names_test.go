//go:build (all || resource_repository_policy_reserved_names) && !exclude_resource_repository_policy_reserved_names

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccRepositoryPolicyReservedNames(t *testing.T) {
	testutils.RunTestsInSequence(t, map[string]map[string]func(t *testing.T){
		"RepositoryPolicies": {
			"basic":  testAccRepoPolicyReservedNamesBasic,
			"update": testAccRepoPolicyReservedNamesUpdate,
		},
		"ProjectPolicies": {
			"basic":  testAccProjectPolicyReservedNamesBasic,
			"update": testAccProjectPolicyReservedNamesUpdate,
		},
	})
}

func testAccRepoPolicyReservedNamesBasic(t *testing.T) {
	testutils.LockSharedObjects(t)
	projectID := SharedFixtureProjectID(t)
	reservedNameTfNode := "betterado_repository_policy_reserved_names.test"
	repoName := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyReservedNamesDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRepoPolicyReservedNamesBasic(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(reservedNameTfNode, "enabled", "true"),
				),
			}, {
				ResourceName:      reservedNameTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(reservedNameTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccRepoPolicyReservedNamesUpdate(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	reservedNameTfNode := "betterado_repository_policy_reserved_names.test"
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyReservedNamesDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRepoPolicyReservedNamesBasic(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(reservedNameTfNode, "enabled", "true"),
				),
			}, {
				Config: hclRepoPolicyReservedNamesUpdate(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(reservedNameTfNode, "enabled", "false"),
				),
			}, {
				ResourceName:      reservedNameTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(reservedNameTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccProjectPolicyReservedNamesBasic(t *testing.T) {
	testutils.LockSharedObjects(t)
	projectName := testutils.GenerateResourceName()
	reservedNameTfNode := "betterado_repository_policy_reserved_names.test"
	repoName := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyReservedNamesDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProjectPolicyReservedNamesBasic(projectName, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(reservedNameTfNode, "enabled", "true"),
				),
			}, {
				ResourceName:      reservedNameTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(reservedNameTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccProjectPolicyReservedNamesUpdate(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	reservedNameTfNode := "betterado_repository_policy_reserved_names.test"
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyReservedNamesDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProjectPolicyReservedNamesBasic(projectName, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(reservedNameTfNode, "enabled", "true"),
				),
			}, {
				Config: hclProjectPolicyReservedNamesUpdate(projectName, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(reservedNameTfNode, "enabled", "false"),
				),
			}, {
				ResourceName:      reservedNameTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(reservedNameTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func hclPolicyReservedNamesResourceTemplate(projectID string, repoName string) string {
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

func hclRepoPolicyReservedNamesBasic(projectID string, repoName string) string {
	repoBlock := hclPolicyReservedNamesResourceTemplate(projectID, repoName)
	return fmt.Sprintf(`
%s

resource "betterado_repository_policy_reserved_names" "test" {
  project_id     = %[2]q
  enabled        = true
  blocking       = true
  repository_ids = [betterado_git_repository.test.id]
}`, repoBlock, projectID)
}

func hclRepoPolicyReservedNamesUpdate(projectID string, repoName string) string {
	repoBlock := hclPolicyReservedNamesResourceTemplate(projectID, repoName)
	return fmt.Sprintf(`
%s

resource "betterado_repository_policy_reserved_names" "test" {
  project_id     = %[2]q
  enabled        = false
  blocking       = true
  repository_ids = [betterado_git_repository.test.id]
}`, repoBlock, projectID)
}

func hclProjectPolicyReservedNamesBasic(projectName string, repoName string) string {
	repoBlock := hclProjectWidePolicyProjectAndRepo(projectName, repoName)
	return fmt.Sprintf(`
%s

resource "betterado_repository_policy_reserved_names" "test" {
  project_id = betterado_project.test.id
  enabled    = true
  blocking   = true
  depends_on = [betterado_git_repository.test]
}`, repoBlock)
}

func hclProjectPolicyReservedNamesUpdate(projectName string, repoName string) string {
	repoBlock := hclProjectWidePolicyProjectAndRepo(projectName, repoName)
	return fmt.Sprintf(`
%s

resource "betterado_repository_policy_reserved_names" "test" {
  project_id = betterado_project.test.id
  enabled    = false
  blocking   = true
  depends_on = [betterado_git_repository.test]
}`, repoBlock)
}

// TestAccRepositoryPolicyReservedNames_attributes sets every added attribute to a non-default
// value, then changes them: the policy disabled and non-blocking, then enabled and blocking,
// with the enterprise flag flipping each time.
func TestAccRepositoryPolicyReservedNames_attributes(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()
	node := "betterado_repository_policy_reserved_names.test"
	repoNode := "betterado_git_repository.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyReservedNamesDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRepoPolicyReservedNames(projectID, repoName, false, false, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "enabled", "false"),
					resource.TestCheckResourceAttr(node, "blocking", "false"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "true"),
					resource.TestCheckResourceAttr(node, "revision", "1"),
					resource.TestCheckResourceAttrSet(node, "created_by"),
					resource.TestCheckResourceAttrSet(node, "created_date"),
					resource.TestCheckResourceAttrPair(node, "repository_ids.0", repoNode, "id"),
					checkRepoPolicyReservedNamesAgainstAPIForRepo(node, repoNode, false, false, true),
				),
			},
			{
				Config:             hclRepoPolicyReservedNames(projectID, repoName, false, false, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclRepoPolicyReservedNames(projectID, repoName, true, true, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "enabled", "true"),
					resource.TestCheckResourceAttr(node, "blocking", "true"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					resource.TestCheckResourceAttr(node, "revision", "2"),
					resource.TestCheckResourceAttrSet(node, "created_by"),
					resource.TestCheckResourceAttrSet(node, "created_date"),
					checkRepoPolicyReservedNamesAgainstAPIForRepo(node, repoNode, true, true, false),
				),
			},
			{
				Config:             hclRepoPolicyReservedNames(projectID, repoName, true, true, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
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
