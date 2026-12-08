//go:build (all || resource_environment_permissions) && !exclude_resource_environment_permissions

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccEnvironmentPermissions_environmentScope sets a group's permissions on
// one environment of the standing fixture project, asserts them on the live
// ACL, updates them in place, imports the resource and checks the destroy
// removes the entry. The principal is a group the test creates.
func TestAccEnvironmentPermissions_environmentScope(t *testing.T) {
	envName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	tf := "betterado_environment_permissions.test"
	legacy := ""

	initial := map[string]string{"View": "allow", "Use": "allow", "ManageHistory": "deny"}
	updated := map[string]string{"View": "deny", "Use": "notset", "ManageHistory": "deny", "Create": "allow"}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             sp20AccCheckACEGone(sp20EnvironmentNamespace, sp20AccTokenFromResource("betterado_environment_permissions"), &legacy),
		Steps: []resource.TestStep{
			{
				Config: hclEnvironmentPermissions(envName, groupName, initial),
				Check: resource.ComposeTestCheckFunc(
					sp20AccRememberLegacyDescriptor("betterado_group.principal", &legacy),
					resource.TestCheckResourceAttrPair(tf, "project_id", "data.betterado_project.fixture", "id"),
					resource.TestCheckResourceAttrPair(tf, "environment_id", "betterado_environment.test", "id"),
					resource.TestCheckResourceAttrPair(tf, "principal", "betterado_group.principal", "descriptor"),
					resource.TestCheckResourceAttr(tf, "replace", "true"),
					resource.TestCheckResourceAttr(tf, "permissions.%", "3"),
					resource.TestCheckResourceAttr(tf, "permissions.View", "allow"),
					resource.TestCheckResourceAttr(tf, "permissions.Use", "allow"),
					resource.TestCheckResourceAttr(tf, "permissions.ManageHistory", "deny"),
					sp20AccCheckServerPermissions(tf, sp20EnvironmentNamespace, "acceptance-resource-environment-permissions", initial),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclEnvironmentPermissions(envName, groupName, initial),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by "<token>/<principal>": every allowed or denied action comes back.
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Update in place: a value changes, one is cleared, one is added.
			{
				Config: hclEnvironmentPermissions(envName, groupName, updated),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "permissions.View", "deny"),
					resource.TestCheckResourceAttr(tf, "permissions.Use", "notset"),
					resource.TestCheckResourceAttr(tf, "permissions.Create", "allow"),
					sp20AccCheckServerPermissions(tf, sp20EnvironmentNamespace, "acceptance-resource-environment-permissions", updated),
				),
			},
			{
				Config:             hclEnvironmentPermissions(envName, groupName, updated),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccEnvironmentPermissions_replace proves what replace does: with replace = false a permission the
// configuration stops naming is kept, with replace = true it is cleared from the principal's entry.
func TestAccEnvironmentPermissions_replace(t *testing.T) {
	envName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	tf := "betterado_environment_permissions.test"
	legacy := ""
	const evidence = "acceptance-resource-environment-permissions"
	replaced := hclEnvironmentPermissionsExtra(envName, groupName, "replace = true", map[string]string{"View": "allow"})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             sp20AccCheckACEGone(sp20EnvironmentNamespace, sp20AccTokenFromResource("betterado_environment_permissions"), &legacy),
		Steps: []resource.TestStep{
			{
				Config: hclEnvironmentPermissionsExtra(envName, groupName, "replace = false", map[string]string{"View": "allow", "Use": "deny"}),
				Check: resource.ComposeTestCheckFunc(
					sp20AccRememberLegacyDescriptor("betterado_group.principal", &legacy),
					resource.TestCheckResourceAttr(tf, "replace", "false"),
					sp20AccCheckServerPermissions(tf, sp20EnvironmentNamespace, evidence, map[string]string{"View": "allow", "Use": "deny"}),
				),
			},
			{
				// Merge: Use is no longer named and is left as it is.
				Config: hclEnvironmentPermissionsExtra(envName, groupName, "replace = false", map[string]string{"View": "allow"}),
				Check:  sp20AccCheckServerPermissions(tf, sp20EnvironmentNamespace, evidence, map[string]string{"View": "allow", "Use": "deny"}),
			},
			{
				// Replace: whatever the configuration does not name is cleared from the entry.
				Config: replaced,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "replace", "true"),
					sp20AccCheckServerPermissions(tf, sp20EnvironmentNamespace, evidence, map[string]string{"View": "allow", "Use": "notset"}),
				),
			},
			{
				Config:             replaced,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccEnvironmentPermissions_projectScope sets a group's permissions on
// every environment of the fixture project (no environment_id).
func TestAccEnvironmentPermissions_projectScope(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	tf := "betterado_environment_permissions.test"
	legacy := ""
	perms := map[string]string{"View": "allow", "Administer": "deny"}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             sp20AccCheckACEGone(sp20EnvironmentNamespace, sp20AccTokenFromResource("betterado_environment_permissions"), &legacy),
		Steps: []resource.TestStep{
			{
				Config: hclEnvironmentPermissionsProject(groupName, perms),
				Check: resource.ComposeTestCheckFunc(
					sp20AccRememberLegacyDescriptor("betterado_group.principal", &legacy),
					resource.TestCheckNoResourceAttr(tf, "environment_id"),
					resource.TestCheckResourceAttr(tf, "permissions.View", "allow"),
					resource.TestCheckResourceAttr(tf, "permissions.Administer", "deny"),
					sp20AccCheckServerPermissions(tf, sp20EnvironmentNamespace, "acceptance-resource-environment-permissions-project", perms),
				),
			},
			{
				Config:             hclEnvironmentPermissionsProject(groupName, perms),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func hclEnvironmentPermissionsFixture(groupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

resource "betterado_group" "principal" {
  scope        = data.betterado_project.fixture.id
  display_name = %[2]q
}
`, SharedFixtureProjectName, groupName)
}

func hclEnvironmentPermissions(envName, groupName string, perms map[string]string) string {
	return hclEnvironmentPermissionsExtra(envName, groupName, "", perms)
}

// hclEnvironmentPermissionsExtra is hclEnvironmentPermissions with more arguments of the resource, such as replace.
func hclEnvironmentPermissionsExtra(envName, groupName, extra string, perms map[string]string) string {
	return hclEnvironmentPermissionsFixture(groupName) + fmt.Sprintf(`
resource "betterado_environment" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
}

resource "betterado_environment_permissions" "test" {
  project_id     = data.betterado_project.fixture.id
  environment_id = betterado_environment.test.id
  principal      = betterado_group.principal.descriptor
  %[3]s
  permissions = {
    %[2]s
  }
}
`, envName, sp20AccHclPermissions(perms), extra)
}

func hclEnvironmentPermissionsProject(groupName string, perms map[string]string) string {
	return hclEnvironmentPermissionsFixture(groupName) + fmt.Sprintf(`
resource "betterado_environment_permissions" "test" {
  project_id = data.betterado_project.fixture.id
  principal  = betterado_group.principal.descriptor
  permissions = {
    %[1]s
  }
}
`, sp20AccHclPermissions(perms))
}
