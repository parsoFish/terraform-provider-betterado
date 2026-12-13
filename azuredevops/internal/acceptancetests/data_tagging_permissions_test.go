//go:build (all || data_tagging_permissions) && !exclude_data_tagging_permissions

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The data source reads what the resource wrote (security-permissions-095).
func TestAccTaggingPermissionsDataSource_basic(t *testing.T) {
	testutils.LockSharedObjects(t)
	groupName := testutils.GenerateResourceName()
	config := taggingPermissionsHCL(groupName, map[string]string{
		"Enumerate": "allow",
		"Delete":    "deny",
	}, "") + `
data "betterado_tagging_permissions" "test" {
  project_id = betterado_tagging_permissions.test.project_id
  principal  = betterado_tagging_permissions.test.principal
}
`
	const node = "data.betterado_tagging_permissions.test"
	var who taggingPermissionsIdentity

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             who.checkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					who.remember(taggingPermissionsNode),
					resource.TestCheckResourceAttrPair(node, "id", taggingPermissionsNode, "id"),
					resource.TestCheckResourceAttr(node, "permissions.%", "4"),
					resource.TestCheckResourceAttr(node, "permissions.Enumerate", "allow"),
					resource.TestCheckResourceAttr(node, "permissions.Create", "notset"),
					resource.TestCheckResourceAttr(node, "permissions.Update", "notset"),
					resource.TestCheckResourceAttr(node, "permissions.Delete", "deny"),
					resource.TestCheckResourceAttrPair(node, "inherit_permissions", taggingPermissionsNode, "inherit_permissions"),
					resource.TestCheckResourceAttr(node, "effective_permissions.Enumerate", "allow"),
					resource.TestCheckResourceAttr(node, "effective_permissions.Delete", "deny"),
					resource.TestCheckResourceAttr(node, "inherited_permissions.%", "4"),
				),
			},
		},
	})
}
