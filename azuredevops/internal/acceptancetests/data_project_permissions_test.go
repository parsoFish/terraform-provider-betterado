//go:build (all || data_project_permissions) && !exclude_data_project_permissions

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccProjectPermissionsDataSource reads the permissions of a group on the
// fixture project back through the data source after the resource set them.
func TestAccProjectPermissionsDataSource(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	tf := "data.betterado_project_permissions.test"

	config := hclProjectPermissionsAcc(groupName, "", `    WORK_ITEM_MOVE      = "allow"
    DELETE_TEST_RESULTS = "deny"`) + `
data "betterado_project_permissions" "test" {
  project_id = betterado_project_permissions.test.project_id
  principal  = betterado_project_permissions.test.principal
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             projectPermissionsAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPair(tf, "project_id", "betterado_project_permissions.test", "project_id"),
					resource.TestCheckResourceAttrSet(tf, "inherit_permissions"),
					resource.TestCheckResourceAttr(tf, "permissions.WORK_ITEM_MOVE", "allow"),
					resource.TestCheckResourceAttr(tf, "permissions.DELETE_TEST_RESULTS", "deny"),
					resource.TestCheckResourceAttr(tf, "permissions.EDIT_BUILD_STATUS", "notset"),
					resource.TestCheckResourceAttr(tf, "effective_permissions.WORK_ITEM_MOVE", "allow"),
					resource.TestCheckResourceAttr(tf, "effective_permissions.DELETE_TEST_RESULTS", "deny"),
					resource.TestCheckResourceAttrSet(tf, "inherited_permissions.WORK_ITEM_MOVE"),
				),
			},
		},
	})
}
