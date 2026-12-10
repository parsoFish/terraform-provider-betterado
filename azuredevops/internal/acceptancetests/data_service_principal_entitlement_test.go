//go:build (all || data_service_principal_entitlement) && !exclude_data_service_principal_entitlement

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The data source needs a service principal entitlement to read, which in turn
// needs an Entra-backed organization and a service principal object id.
func TestAccServicePrincipalEntitlementDataSource_basic(t *testing.T) {
	servicePrincipalId := os.Getenv("AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID")
	if servicePrincipalId == "" {
		t.Skip("Skip test due to `AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID` not set")
	}
	dataNode := "data.betterado_service_principal_entitlement.service_principal"
	resNode := "betterado_service_principal_entitlement.service_principal"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{"AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID"}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicePrincipalEntitlementDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicePrincipalEntitlementDataSource(servicePrincipalId),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dataNode, "id", resNode, "id"),
					resource.TestCheckResourceAttr(dataNode, "origin_id", servicePrincipalId),
					resource.TestCheckResourceAttr(dataNode, "account_license_type", "stakeholder"),
					resource.TestCheckResourceAttr(dataNode, "licensing_source", "account"),
					resource.TestCheckResourceAttr(dataNode, "subject_kind", "servicePrincipal"),
					resource.TestCheckResourceAttrSet(dataNode, "display_name"),
					resource.TestCheckResourceAttrSet(dataNode, "descriptor"),
					resource.TestCheckResourceAttrSet(dataNode, "principal_name"),
					resource.TestCheckResourceAttrSet(dataNode, "date_created"),
					resource.TestCheckResourceAttrSet(dataNode, "license_display_name"),
					resource.TestCheckResourceAttrSet(dataNode, "license_status"),
					resource.TestCheckResourceAttrSet(dataNode, "github_license_type"),
					resource.TestCheckResourceAttrSet(dataNode, "group_assignments.#"),
					resource.TestCheckResourceAttrSet(dataNode, "project_entitlements.#"),
					checkServicePrincipalEntitlementDataMatchesAPI(dataNode),
				),
			},
		},
	})
}

// checkServicePrincipalEntitlementDataMatchesAPI compares the data source's display name with the
// service's own answer and records the response as live evidence.
func checkServicePrincipalEntitlementDataMatchesAPI(dataNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[dataNode]
		if !ok {
			return fmt.Errorf("Did not find %s in the TF state", dataNode)
		}
		id, err := uuid.Parse(ds.Primary.ID)
		if err != nil {
			return fmt.Errorf("Parsing ServicePrincipalEntitlement ID, got %s: %v", ds.Primary.ID, err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("failed to build ADO client: %v", err)
		}
		spe, err := clients.MemberEntitleManagementClient.GetServicePrincipalEntitlement(context.Background(),
			memberentitlementmanagement.GetServicePrincipalEntitlementArgs{ServicePrincipalId: &id})
		if err != nil {
			return fmt.Errorf("ServicePrincipalEntitlement with ID=%s cannot be read: %v", id, err)
		}
		if spe.ServicePrincipal == nil || spe.ServicePrincipal.DisplayName == nil ||
			ds.Primary.Attributes["display_name"] != *spe.ServicePrincipal.DisplayName {
			return fmt.Errorf("data source display_name %q does not match the service", ds.Primary.Attributes["display_name"])
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/memberentitlementmanagement/serviceprincipalentitlements/%s?api-version=7.1", orgURL, id)
		_ = testutils.CaptureLiveEvidence("acceptance-data-sp-entitlement", url, spe)
		return nil
	}
}

func hclServicePrincipalEntitlementDataSource(servicePrincipalId string) string {
	return fmt.Sprintf(`
resource "betterado_service_principal_entitlement" "service_principal" {
  origin_id            = "%s"
  origin               = "aad"
  account_license_type = "stakeholder"
}

data "betterado_service_principal_entitlement" "service_principal" {
  id = betterado_service_principal_entitlement.service_principal.id
}`, servicePrincipalId)
}
