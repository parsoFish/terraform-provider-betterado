//go:build (all || data_workitemtrackingprocess_process_permissions) && !exclude_data_workitemtrackingprocess_process_permissions

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccWorkitemtrackingprocessProcessPermissionsDataSource_basic(t *testing.T) {
	processName := testutils.GenerateResourceName()
	const dataNode = "data.betterado_workitemtrackingprocess_process_permissions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProcessDestroyed,
		Steps: []resource.TestStep{
			{
				// The service answers reads from before a write for a few seconds, so the
				// permissions are written and seen live before the data source reads them.
				Config: hclWitProcessPermissionsData(processName, false),
				Check:  checkWitProcessPermissionsLive(witProcessPermissionsAccNode, map[string]string{"Edit": "allow", "Delete": "deny"}),
			},
			{
				Config: hclWitProcessPermissionsData(processName, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dataNode, "id", witProcessPermissionsAccNode, "id"),
					resource.TestCheckResourceAttrPair(dataNode, "process_id", witProcessPermissionsAccNode, "process_id"),
					resource.TestCheckResourceAttr(dataNode, "permissions.Edit", "allow"),
					resource.TestCheckResourceAttr(dataNode, "permissions.Delete", "deny"),
					resource.TestCheckResourceAttr(dataNode, "permissions.Create", "notset"),
					resource.TestCheckResourceAttrSet(dataNode, "inherit_permissions"),
					resource.TestCheckResourceAttr(dataNode, "effective_permissions.Edit", "allow"),
					resource.TestCheckResourceAttr(dataNode, "effective_permissions.Delete", "deny"),
					resource.TestCheckResourceAttrSet(dataNode, "inherited_permissions.%"),
				),
			},
		},
	})
}

func hclWitProcessPermissionsData(processName string, withData bool) string {
	config := fmt.Sprintf(`
%[1]s

resource "betterado_workitemtrackingprocess_process" "test" {
  name                   = %[2]q
  parent_process_type_id = %[3]q
}

resource "betterado_workitemtrackingprocess_process_permissions" "test" {
  process_id = betterado_workitemtrackingprocess_process.test.id
  principal  = data.betterado_group.readers.descriptor
  permissions = {
    Edit   = "allow"
    Delete = "deny"
  }
}
`, hclWitProcessPermissionsReaders(), processName, agileSystemProcessTypeId)
	if !withData {
		return config
	}
	return config + `
data "betterado_workitemtrackingprocess_process_permissions" "test" {
  process_id = betterado_workitemtrackingprocess_process_permissions.test.process_id
  principal  = betterado_workitemtrackingprocess_process_permissions.test.principal
}
`
}
