package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataSecurityNamespaceToken_workItemQueryFolders tests token generation for Work Item Query Folders namespace
func TestAccDataSecurityNamespaceToken_workItemQueryFolders(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_workItemQueryFolders(projectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "token"),
					resource.TestCheckOutput("token_matches", "true"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_workItemQueryFolders(projectName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "WorkItemQueryFolders"
  identifiers = {
    project_id = betterado_project.test.id
  }
}

output "token_matches" {
  value = data.betterado_security_namespace_token.test.token == "$/${betterado_project.test.id}"
}
`, projectName)
}

// TestAccDataSecurityNamespaceToken_analytics tests token generation for Analytics namespace
func TestAccDataSecurityNamespaceToken_analytics(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_analytics(projectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "token"),
					resource.TestCheckOutput("token_matches", "true"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_analytics(projectName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "Analytics"
  identifiers = {
    project_id = betterado_project.test.id
  }
}

output "token_matches" {
  value = data.betterado_security_namespace_token.test.token == "$/${betterado_project.test.id}"
}
`, projectName)
}

// TestAccDataSecurityNamespaceToken_analyticsViews tests token generation for AnalyticsViews namespace
func TestAccDataSecurityNamespaceToken_analyticsViews(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_analyticsViews(projectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "token"),
					resource.TestCheckOutput("token_matches", "true"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_analyticsViews(projectName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

data "betterado_security_namespace_token" "test" {
  namespace_name = "AnalyticsViews"
  identifiers = {
    project_id = betterado_project.test.id
  }
}

output "token_matches" {
  value = data.betterado_security_namespace_token.test.token == "$/Shared/${betterado_project.test.id}"
}
`, projectName)
}

// TestAccDataSecurityNamespaceToken_process tests token generation for Process namespace
func TestAccDataSecurityNamespaceToken_process(t *testing.T) {
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_process(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "token", "$PROCESS:"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_process() string {
	return `
data "betterado_security_namespace_token" "test" {
  namespace_name = "Process"
}
`
}

// TestAccDataSecurityNamespaceToken_auditLog tests token generation for AuditLog namespace
func TestAccDataSecurityNamespaceToken_auditLog(t *testing.T) {
	if !isAzureDevOpsServices() {
		t.Skip("Skipping test because AuditLog namespace is only available in Azure DevOps Services (dev.azure.com), not Azure DevOps Server")
	}
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_auditLog(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "token", "AllPermissions"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_auditLog() string {
	return `
data "betterado_security_namespace_token" "test" {
  namespace_name = "AuditLog"
}
`
}

// TestAccDataSecurityNamespaceToken_buildAdministration tests token generation for BuildAdministration namespace
func TestAccDataSecurityNamespaceToken_buildAdministration(t *testing.T) {
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_buildAdministration(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "token", "BuildPrivileges"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_buildAdministration() string {
	return `
data "betterado_security_namespace_token" "test" {
  namespace_name = "BuildAdministration"
}
`
}

// TestAccDataSecurityNamespaceToken_server tests token generation for Server namespace
func TestAccDataSecurityNamespaceToken_server(t *testing.T) {
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_server(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "token", "FrameworkGlobalSecurity"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_server() string {
	return `
data "betterado_security_namespace_token" "test" {
  namespace_name = "Server"
}
`
}

// TestAccDataSecurityNamespaceToken_versionControlPrivileges tests token generation for VersionControlPrivileges namespace
func TestAccDataSecurityNamespaceToken_versionControlPrivileges(t *testing.T) {
	tfNode := "data.betterado_security_namespace_token.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityNamespaceToken_versionControlPrivileges(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "token", "Global"),
				),
			},
		},
	})
}

func hclDataSecurityNamespaceToken_versionControlPrivileges() string {
	return `
data "betterado_security_namespace_token" "test" {
  namespace_name = "VersionControlPrivileges"
}
`
}
