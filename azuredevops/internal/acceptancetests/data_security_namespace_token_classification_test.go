package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataSecurityNamespaceToken_css tests token generation for CSS (Areas) namespace
func TestAccDataSecurityNamespaceToken_css(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_css(projectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "token"),
					resource.TestCheckOutput("token_matches", "true"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_css(projectName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "CSS"
  identifiers = {
    project_id = betterado_project.test.id
  }
}

output "token_matches" {
  value = startswith(data.betterado_security_namespace_token.test.token, "vstfs:///Classification/Node/") ? "true" : "false"
}
`, projectName)
}

// TestAccDataSecurityNamespaceToken_iteration tests token generation for Iteration namespace
func TestAccDataSecurityNamespaceToken_iteration(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_iteration(projectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "token"),
					resource.TestCheckOutput("token_matches", "true"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_iteration(projectName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "Iteration"
  identifiers = {
    project_id = betterado_project.test.id
  }
}

output "token_matches" {
  value = startswith(data.betterado_security_namespace_token.test.token, "vstfs:///Classification/Node/") ? "true" : "false"
}
`, projectName)
}

// TestAccDataSecurityNamespaceToken_tagging_project tests token generation for Tagging namespace (project level)
func TestAccDataSecurityNamespaceToken_tagging_project(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_tagging_project(projectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "token"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_tagging_project(projectName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "Tagging"
  identifiers = {
    project_id = betterado_project.test.id
  }
}
`, projectName)
}

// TestAccDataSecurityNamespaceToken_tagging_collection tests token generation for Tagging namespace (collection level)
func TestAccDataSecurityNamespaceToken_tagging_collection(t *testing.T) {
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_tagging_collection(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "token", ""),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_tagging_collection() string {
	return `
data "betterado_security_namespace_token" "test" {
  namespace_name = "Tagging"
}
`
}

// TestAccDataSecurityNamespaceToken_serviceHooks_project tests token generation for Service Hooks namespace (project level)
func TestAccDataSecurityNamespaceToken_serviceHooks_project(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_serviceHooks_project(projectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "token"),
					resource.TestCheckOutput("token_matches", "true"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_serviceHooks_project(projectName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "ServiceHooks"
  identifiers = {
    project_id = betterado_project.test.id
  }
}

output "token_matches" {
  value = data.betterado_security_namespace_token.test.token == "PublisherSecurity/${betterado_project.test.id}"
}
`, projectName)
}

// TestAccDataSecurityNamespaceToken_serviceHooks_collection tests token generation for Service Hooks namespace (collection level)
func TestAccDataSecurityNamespaceToken_serviceHooks_collection(t *testing.T) {
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_serviceHooks_collection(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "token", "PublisherSecurity"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_serviceHooks_collection() string {
	return `
data "betterado_security_namespace_token" "test" {
  namespace_name = "ServiceHooks"
}
`
}
