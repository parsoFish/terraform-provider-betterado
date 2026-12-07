package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// Validates that a configuration containing a project group lookup is able to read the resource correctly.
// Because this is a data source, there are no resources to inspect in AzDO
func TestAccServicePrincipalDataSource_Read_HappyPath(t *testing.T) {
	if os.Getenv("AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID") == "" {
		t.Skip("Skip test due to `AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID` not set")
	}
	servicePrincipalObjectId := os.Getenv("AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID")

	tfBuildDefNode := "data.betterado_service_principal.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclServicePrincipalDataBasic(servicePrincipalObjectId),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfBuildDefNode, "display_name"),
					resource.TestCheckResourceAttrSet(tfBuildDefNode, "id"),
					resource.TestCheckResourceAttrSet(tfBuildDefNode, "origin"),
					resource.TestCheckResourceAttrSet(tfBuildDefNode, "origin_id"),
					resource.TestCheckResourceAttrSet(tfBuildDefNode, "service_principal_id"),
					resource.TestCheckResourceAttrSet(tfBuildDefNode, "subject_kind"),
					resource.TestCheckResourceAttrSet(tfBuildDefNode, "domain"),
					resource.TestCheckResourceAttrSet(tfBuildDefNode, "principal_name"),
					resource.TestCheckResourceAttrSet(tfBuildDefNode, "application_id"),
				),
			},
		},
	})
}

func hclServicePrincipalDataBasic(servicePrincipalObjectId string) string {
	return fmt.Sprintf(`
%s
data "betterado_service_principal" "test" {
  display_name = betterado_service_principal_entitlement.test.display_name
}`, testutils.HclServicePrincipleEntitlementResource(servicePrincipalObjectId))
}
