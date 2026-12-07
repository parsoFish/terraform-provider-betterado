//go:build (all || resource_taskgroup_permissions) && !exclude_resource_taskgroup_permissions

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccTaskGroupPermissions_taskGroupScope sets a group's permissions on one
// task group of the standing fixture project, asserts them on the live ACL,
// updates them, imports the resource and checks the destroy.
func TestAccTaskGroupPermissions_taskGroupScope(t *testing.T) {
	tgName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	tf := "betterado_taskgroup_permissions.test"
	legacy := ""

	initial := map[string]string{"Administer": "allow", "Edit": "allow", "Delete": "deny"}
	updated := map[string]string{"Administer": "deny", "Edit": "notset", "Delete": "deny"}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             sp20AccCheckACEGone(sp20MetaTaskNamespace, sp20AccTokenFromResource("betterado_taskgroup_permissions"), &legacy),
		Steps: []resource.TestStep{
			{
				Config: hclTaskGroupPermissions(tgName, groupName, initial),
				Check: resource.ComposeTestCheckFunc(
					sp20AccRememberLegacyDescriptor("betterado_group.principal", &legacy),
					resource.TestCheckResourceAttrPair(tf, "project_id", "data.betterado_project.fixture", "id"),
					resource.TestCheckResourceAttrPair(tf, "task_group_id", "betterado_task_group.test", "id"),
					resource.TestCheckResourceAttrPair(tf, "principal", "betterado_group.principal", "descriptor"),
					resource.TestCheckResourceAttr(tf, "permissions.%", "3"),
					resource.TestCheckResourceAttr(tf, "permissions.Administer", "allow"),
					resource.TestCheckResourceAttr(tf, "permissions.Edit", "allow"),
					resource.TestCheckResourceAttr(tf, "permissions.Delete", "deny"),
					sp20AccCheckServerPermissions(tf, sp20MetaTaskNamespace, "acceptance-resource-taskgroup-permissions", initial),
				),
			},
			{
				Config:             hclTaskGroupPermissions(tgName, groupName, initial),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: hclTaskGroupPermissions(tgName, groupName, updated),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "permissions.Administer", "deny"),
					resource.TestCheckResourceAttr(tf, "permissions.Edit", "notset"),
					sp20AccCheckServerPermissions(tf, sp20MetaTaskNamespace, "acceptance-resource-taskgroup-permissions", updated),
				),
			},
			{
				Config:             hclTaskGroupPermissions(tgName, groupName, updated),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclTaskGroupPermissions(tgName, groupName string, perms map[string]string) string {
	return hclEnvironmentPermissionsFixture(groupName) + fmt.Sprintf(`
resource "betterado_task_group" "test" {
  project_id    = data.betterado_project.fixture.id
  name          = %[1]q
  friendly_name = %[1]q
  category      = "Build"

  version = [{
    major = 1
    minor = 0
    patch = 0
  }]

  task = [{
    display_name = "Echo Step"
    task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
    task_version = "2.*"
  }]
}

resource "betterado_taskgroup_permissions" "test" {
  project_id    = data.betterado_project.fixture.id
  task_group_id = betterado_task_group.test.id
  principal     = betterado_group.principal.descriptor
  permissions = {
    %[2]s
  }
}
`, tgName, sp20AccHclPermissions(perms))
}
