//go:build (all || data_servicehook_permissions) && !exclude_data_servicehook_permissions

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The data source reads the token the resource test writes, so it runs serially with it.
func TestAccServiceHookPermissionsDataSource_basic(t *testing.T) {
	testutils.LockSharedObjects(t)
	const tfNode = "data.betterado_servicehook_permissions.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookPermissionsCleared(servicehookPermissionsAccNode, "ViewSubscriptions", "PublishEvents", "EditSubscriptions"),
		Steps: []resource.TestStep{
			{
				Config: hclServiceHookPermissionsDataSource(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "permissions.ViewSubscriptions", "allow"),
					resource.TestCheckResourceAttr(tfNode, "permissions.PublishEvents", "deny"),
					resource.TestCheckResourceAttr(tfNode, "permissions.EditSubscriptions", "notset"),
					resource.TestCheckResourceAttrSet(tfNode, "inherit_permissions"),
					resource.TestCheckResourceAttr(tfNode, "effective_permissions.ViewSubscriptions", "allow"),
					resource.TestCheckResourceAttr(tfNode, "effective_permissions.PublishEvents", "deny"),
					resource.TestCheckResourceAttrSet(tfNode, "inherited_permissions.%"),
					resource.TestCheckResourceAttrPair(tfNode, "id", servicehookPermissionsAccNode, "id"),
				),
			},
		},
	})
}

// hclServiceHookPermissionsDataSource sets two permissions of the shared fixture
// project's Readers group and reads them back through the data source.
func hclServiceHookPermissionsDataSource() string {
	return hclServiceHookPermissions("", `ViewSubscriptions = "allow"`, `PublishEvents     = "deny"`) + fmt.Sprintf(`
data "betterado_servicehook_permissions" "test" {
  project_id = data.betterado_project.fixture.id
  principal  = data.betterado_group.readers.descriptor
  depends_on = [%s]
}
`, servicehookPermissionsAccNode)
}
