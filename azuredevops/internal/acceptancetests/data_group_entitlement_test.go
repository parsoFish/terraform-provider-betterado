//go:build (all || data_group_entitlement) && !exclude_data_group_entitlement

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccGroupEntitlementDataSource_ReadsByID(t *testing.T) {
	if os.Getenv(groupEntitlementOptInVar) == "" {
		t.Skipf("Skip test: creating a group entitlement needs the operator opt-in `%s`", groupEntitlementOptInVar)
	}
	resNode := "betterado_group_entitlement.test"
	dsNode := "data.betterado_group_entitlement.test"
	displayName := testutils.GenerateResourceName()
	config := fmt.Sprintf(`
resource "betterado_group_entitlement" "test" {
  display_name         = "%s"
  description          = "data source acceptance group"
  account_license_type = "stakeholder"
}

data "betterado_group_entitlement" "test" {
  id = betterado_group_entitlement.test.id
}`, displayName)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{groupEntitlementOptInVar}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupEntitlementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsNode, "id", resNode, "id"),
					resource.TestCheckResourceAttr(dsNode, "display_name", displayName),
					resource.TestCheckResourceAttr(dsNode, "description", "data source acceptance group"),
					resource.TestCheckResourceAttr(dsNode, "account_license_type", "stakeholder"),
					resource.TestCheckResourceAttr(dsNode, "licensing_source", "account"),
					resource.TestCheckResourceAttrPair(dsNode, "descriptor", resNode, "descriptor"),
					resource.TestCheckResourceAttrPair(dsNode, "principal_name", resNode, "principal_name"),
					resource.TestCheckResourceAttr(dsNode, "origin", "vsts"),
					resource.TestCheckResourceAttr(dsNode, "subject_kind", "group"),
					resource.TestCheckResourceAttr(dsNode, "is_deleted", "false"),
					resource.TestCheckResourceAttr(dsNode, "license_display_name", "Stakeholder"),
					resource.TestCheckResourceAttrSet(dsNode, "status"),
					resource.TestCheckResourceAttrSet(dsNode, "last_executed"),
					resource.TestCheckResourceAttr(dsNode, "project_entitlements.#", "0"),
				),
			},
		},
	})
}
