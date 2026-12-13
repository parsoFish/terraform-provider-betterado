//go:build (all || resource_repository_policy_max_path_length) && !exclude_resource_repository_policy_max_path_length

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccRepositoryPolicyPathLength(t *testing.T) {
	testutils.RunTestsInSequence(t, map[string]map[string]func(t *testing.T){
		"RepositoryPolicies": {
			"basic":  testAccRepoPolicyPathLengthBasic,
			"update": testAccRepoPolicyPathLengthUpdate,
		},
		"ProjectPolicies": {
			"basic":  testAccProjectPolicyPathLengthBasic,
			"update": testAccProjectPolicyPathLengthUpdate,
		},
	})
}

func testAccRepoPolicyPathLengthBasic(t *testing.T) {
	testutils.LockSharedObjects(t)
	projectID := SharedFixtureProjectID(t)
	pathLengthTfNode := "betterado_repository_policy_max_path_length.test"
	repoName := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyMaxPathLengthDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRepoPolicyPathLengthBasic(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pathLengthTfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(pathLengthTfNode, "max_path_length", "500"),
				),
			}, {
				ResourceName:      pathLengthTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(pathLengthTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccRepoPolicyPathLengthUpdate(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	pathLengthTfNode := "betterado_repository_policy_max_path_length.test"
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyMaxPathLengthDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRepoPolicyPathLengthBasic(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pathLengthTfNode, "enabled", "true"),
				),
			}, {
				Config: hclRepoPolicyPathLengthUpdate(projectID, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pathLengthTfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(pathLengthTfNode, "max_path_length", "1000"),
				),
			}, {
				ResourceName:      pathLengthTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(pathLengthTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccProjectPolicyPathLengthBasic(t *testing.T) {
	testutils.LockSharedObjects(t)
	projectName := testutils.GenerateResourceName()
	pathLengthTfNode := "betterado_repository_policy_max_path_length.test"
	repoName := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyMaxPathLengthDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProjectPolicyPathLengthBasic(projectName, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pathLengthTfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(pathLengthTfNode, "max_path_length", "500"),
				),
			}, {
				ResourceName:      pathLengthTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(pathLengthTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccProjectPolicyPathLengthUpdate(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	pathLengthTfNode := "betterado_repository_policy_max_path_length.test"
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyMaxPathLengthDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclProjectPolicyPathLengthBasic(projectName, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pathLengthTfNode, "enabled", "true"),
				),
			}, {
				Config: hclProjectPolicyPathLengthUpdate(projectName, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pathLengthTfNode, "enabled", "true"),
					resource.TestCheckResourceAttr(pathLengthTfNode, "max_path_length", "1000"),
				),
			}, {
				ResourceName:      pathLengthTfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(pathLengthTfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func hclPolicyPathLengthResourceTemplate(projectID string, repoName string) string {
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

func hclRepoPolicyPathLengthBasic(projectID string, repoName string) string {
	repoBlock := hclPolicyPathLengthResourceTemplate(projectID, repoName)
	return fmt.Sprintf(`
%s

resource "betterado_repository_policy_max_path_length" "test" {
  project_id      = %[2]q
  enabled         = true
  blocking        = true
  max_path_length = 500
  repository_ids  = [betterado_git_repository.test.id]
}`, repoBlock, projectID)
}

func hclRepoPolicyPathLengthUpdate(projectID string, repoName string) string {
	repoBlock := hclPolicyPathLengthResourceTemplate(projectID, repoName)
	return fmt.Sprintf(`
%s

resource "betterado_repository_policy_max_path_length" "test" {
  project_id      = %[2]q
  enabled         = true
  blocking        = true
  max_path_length = 1000
  repository_ids  = [betterado_git_repository.test.id]
}`, repoBlock, projectID)
}

func hclProjectPolicyPathLengthBasic(projectName string, repoName string) string {
	repoBlock := hclProjectWidePolicyProjectAndRepo(projectName, repoName)
	return fmt.Sprintf(`
%s

resource "betterado_repository_policy_max_path_length" "test" {
  project_id      = betterado_project.test.id
  enabled         = true
  blocking        = true
  max_path_length = 500
  depends_on      = [betterado_git_repository.test]
}`, repoBlock)
}

func hclProjectPolicyPathLengthUpdate(projectName string, repoName string) string {
	repoBlock := hclProjectWidePolicyProjectAndRepo(projectName, repoName)
	return fmt.Sprintf(`
%s

resource "betterado_repository_policy_max_path_length" "test" {
  project_id      = betterado_project.test.id
  enabled         = true
  blocking        = true
  max_path_length = 1000
  depends_on      = [betterado_git_repository.test]
}`, repoBlock)
}

// TestAccRepositoryPolicyMaxPathLength_attributes sets every added attribute to a non-default
// value, then changes them: a length that is not one of the usual defaults, and the enterprise flag.
func TestAccRepositoryPolicyMaxPathLength_attributes(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()
	node := "betterado_repository_policy_max_path_length.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkRepoPolicyMaxPathLengthDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclRepoPolicyMaxPathLength(projectID, repoName, 321, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "max_path_length", "321"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "true"),
					resource.TestCheckResourceAttr(node, "revision", "1"),
					resource.TestCheckResourceAttrSet(node, "created_by"),
					resource.TestCheckResourceAttrSet(node, "created_date"),
					checkRepoPolicyMaxPathLengthAgainstAPI(node, 321, true),
				),
			},
			{
				Config:             hclRepoPolicyMaxPathLength(projectID, repoName, 321, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclRepoPolicyMaxPathLength(projectID, repoName, 1234, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "max_path_length", "1234"),
					resource.TestCheckResourceAttr(node, "is_enterprise_managed", "false"),
					resource.TestCheckResourceAttr(node, "revision", "2"),
					resource.TestCheckResourceAttrSet(node, "created_by"),
					resource.TestCheckResourceAttrSet(node, "created_date"),
					checkRepoPolicyMaxPathLengthAgainstAPI(node, 1234, false),
				),
			},
			{
				Config:             hclRepoPolicyMaxPathLength(projectID, repoName, 1234, false),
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
