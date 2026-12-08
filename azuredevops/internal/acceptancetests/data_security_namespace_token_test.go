package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// isAzureDevOpsServices checks if the tests are running against Azure DevOps Services (dev.azure.com)
// vs Azure DevOps Server (on-premises)
func isAzureDevOpsServices() bool {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	return strings.Contains(strings.ToLower(orgURL), "dev.azure.com")
}

// TestAccDataSecurityNamespaceToken_collection tests token generation for Collection namespace
func TestAccDataSecurityNamespaceToken_collection(t *testing.T) {
	tfNode := "data.betterado_security_namespace_token.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_collection(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "token", "NAMESPACE:"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_collection() string {
	return `
data "betterado_security_namespace_token" "test" {
  namespace_name = "Collection"
}
`
}

// TestAccDataSecurityNamespaceToken_project tests token generation for Project namespace
func TestAccDataSecurityNamespaceToken_project(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_project(projectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "token"),
					resource.TestCheckOutput("token_matches", "true"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_project(projectName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "Project"
  identifiers = {
    project_id = betterado_project.test.id
  }
}

output "token_matches" {
  value = data.betterado_security_namespace_token.test.token == "$PROJECT:vstfs:///Classification/TeamProject/${betterado_project.test.id}"
}
`, projectName)
}

// TestAccDataSecurityNamespaceToken_gitRepositories_project tests token generation for Git Repositories namespace (project level)
func TestAccDataSecurityNamespaceToken_gitRepositories_project(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_gitRepositories_project(projectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "token"),
					resource.TestCheckOutput("token_matches", "true"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_gitRepositories_project(projectName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "Git Repositories"
  identifiers = {
    project_id = betterado_project.test.id
  }
}

output "token_matches" {
  value = data.betterado_security_namespace_token.test.token == "repoV2/${betterado_project.test.id}"
}
`, projectName)
}

// TestAccDataSecurityNamespaceToken_gitRepositories_repository tests token generation for Git Repositories namespace (repository level)
func TestAccDataSecurityNamespaceToken_gitRepositories_repository(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	repoName := testutils.GenerateResourceName()
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_gitRepositories_repository(projectName, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "token"),
					resource.TestCheckOutput("token_matches", "true"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_gitRepositories_repository(projectName, repoName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

resource "betterado_git_repository" "test" {
  project_id = betterado_project.test.id
  name       = "%[2]s"
  initialization {
    init_type = "Clean"
  }
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "Git Repositories"
  identifiers = {
    project_id    = betterado_project.test.id
    repository_id = betterado_git_repository.test.id
  }
}

output "token_matches" {
  value = data.betterado_security_namespace_token.test.token == "repoV2/${betterado_project.test.id}/${betterado_git_repository.test.id}"
}
`, projectName, repoName)
}

// TestAccDataSecurityNamespaceToken_build_project tests token generation for Build namespace (project level)
func TestAccDataSecurityNamespaceToken_build_project(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_build_project(projectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "token"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_build_project(projectName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "Build"
  identifiers = {
    project_id = betterado_project.test.id
  }
}
`, projectName)
}

// TestAccDataSecurityNamespaceToken_build_path tests token generation for Build namespace (with path)
func TestAccDataSecurityNamespaceToken_build_path(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	folderName := testutils.GenerateResourceName()
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_build_path(projectName, folderName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "token"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_build_path(projectName, folderName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

resource "betterado_build_folder" "test" {
  project_id  = betterado_project.test.id
  path        = "\\%[2]s"
  description = "Test folder"
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "Build"
  identifiers = {
    project_id = betterado_project.test.id
    path       = betterado_build_folder.test.path
  }
}
`, projectName, folderName)
}

// TestAccDataSecurityNamespaceToken_build_definition tests token generation for Build namespace (with definition)
func TestAccDataSecurityNamespaceToken_build_definition(t *testing.T) {
	if !isAzureDevOpsServices() {
		t.Skip("Skipping test because it requires Azure Pipelines agent pool which may not be available in Azure DevOps Server environments")
	}
	projectName := testutils.GenerateResourceName()
	repoName := testutils.GenerateResourceName()
	buildName := testutils.GenerateResourceName()
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_build_definition(projectName, repoName, buildName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "token"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_build_definition(projectName, repoName, buildName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

resource "betterado_git_repository" "test" {
  project_id = betterado_project.test.id
  name       = "%[2]s"
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_build_definition" "test" {
  project_id = betterado_project.test.id
  name       = "%[3]s"

  ci_trigger {
    use_yaml = true
  }

  repository {
    repo_type   = "TfsGit"
    repo_id     = betterado_git_repository.test.id
    branch_name = betterado_git_repository.test.default_branch
    yml_path    = "azure-pipelines.yml"
  }
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "Build"
  identifiers = {
    project_id    = betterado_project.test.id
    definition_id = betterado_build_definition.test.id
  }
}
`, projectName, repoName, buildName)
}
