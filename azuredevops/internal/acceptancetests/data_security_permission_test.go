//go:build (all || data_security_permission) && !exclude_data_security_permission

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccSecurityPermissionDataSource_environmentEntry reads the entry of a
// group on the token of an environment of the standing fixture project that a
// permissions resource has just set, and asserts the explicit, effective and
// inherited permissions of every action of the namespace.
func TestAccSecurityPermissionDataSource_environmentEntry(t *testing.T) {
	envName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	ds := "data.betterado_security_permission.test"
	legacy := ""

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             sp20AccCheckACEGone(sp20EnvironmentNamespace, sp20AccTokenFromResource("betterado_environment_permissions"), &legacy),
		Steps: []resource.TestStep{
			// The entry is written first and read in a later step: a read issued
			// straight after the write can still be served the old entry.
			{
				Config: hclSecurityPermissionData(envName, groupName, false),
				Check: resource.ComposeTestCheckFunc(
					sp20AccRememberLegacyDescriptor("betterado_group.principal", &legacy),
					sp20AccCheckServerPermissions("betterado_environment_permissions.test", sp20EnvironmentNamespace, "acceptance-data-security-permission-setup",
						map[string]string{"View": "allow", "Use": "allow", "ManageHistory": "deny"}),
				),
			},
			{
				Config: hclSecurityPermissionData(envName, groupName, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "namespace_id", sp20EnvironmentNamespace),
					resource.TestCheckResourceAttrPair(ds, "principal", "betterado_group.principal", "descriptor"),
					resource.TestCheckResourceAttrSet(ds, "id"),
					// Every action of the Environment namespace is reported.
					resource.TestCheckResourceAttr(ds, "permissions.%", "6"),
					resource.TestCheckResourceAttr(ds, "permissions.View", "allow"),
					resource.TestCheckResourceAttr(ds, "permissions.Use", "allow"),
					resource.TestCheckResourceAttr(ds, "permissions.ManageHistory", "deny"),
					resource.TestCheckResourceAttr(ds, "permissions.Administer", "notset"),
					resource.TestCheckResourceAttr(ds, "effective_permissions.%", "6"),
					resource.TestCheckResourceAttr(ds, "effective_permissions.View", "allow"),
					resource.TestCheckResourceAttr(ds, "effective_permissions.ManageHistory", "deny"),
					resource.TestCheckResourceAttr(ds, "inherited_permissions.%", "6"),
					resource.TestCheckResourceAttr(ds, "inherit_permissions", "true"),
				),
			},
		},
	})
}

func hclSecurityPermissionData(envName, groupName string, withData bool) string {
	dataSource := ""
	if withData {
		dataSource = fmt.Sprintf(`
data "betterado_security_permission" "test" {
  namespace_id = %q
  token        = "Environments/${data.betterado_project.fixture.id}/${betterado_environment.test.id}"
  principal    = betterado_group.principal.descriptor
}
`, sp20EnvironmentNamespace)
	}
	return hclEnvironmentPermissionsFixture(groupName) + fmt.Sprintf(`
resource "betterado_environment" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
}

resource "betterado_environment_permissions" "test" {
  project_id     = data.betterado_project.fixture.id
  environment_id = betterado_environment.test.id
  principal      = betterado_group.principal.descriptor
  permissions = {
    View          = "allow"
    Use           = "allow"
    ManageHistory = "deny"
  }
}
%[2]s
`, envName, dataSource)
}
