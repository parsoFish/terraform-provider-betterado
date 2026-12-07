//go:build (all || data_serviceendpoint_azurerm) && !exclude_data_serviceendpoint_azurerm

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const azureRMDataNode = "data.betterado_serviceendpoint_azurerm.test"

// hclAzureRMDataSource returns an AzureRM service endpoint in the shared fixture project and a
// data source reading it back, by ID or by name.
func hclAzureRMDataSource(name, scheme, credentials, lookup string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_azurerm" "test" {
  project_id                             = data.betterado_project.test.id
  service_endpoint_name                  = %[2]q
  description                            = "described for the data source"
  azurerm_spn_tenantid                   = "%[5]s"
  azurerm_subscription_id                = "%[6]s"
  azurerm_subscription_name              = "Subscription"
  service_endpoint_authentication_scheme = %[3]q
  credentials {
%[4]s
  }
}

data "betterado_serviceendpoint_azurerm" "test" {
%[7]s
}
`, SharedFixtureProjectName, name, scheme, credentials, uuid.New().String(), uuid.New().String(), lookup)
}

const (
	azureRMLookupByID = `  project_id          = data.betterado_project.test.id
  service_endpoint_id = betterado_serviceendpoint_azurerm.test.id`
	azureRMLookupByName = `  project_id            = data.betterado_project.test.id
  service_endpoint_name = betterado_serviceendpoint_azurerm.test.service_endpoint_name`
)

func TestAccServiceEndpointAzureRM_dataSource_with_serviceEndpointID(t *testing.T) {
	name := testutils.GenerateResourceName()
	credentials := fmt.Sprintf("    serviceprincipalid  = %q\n    serviceprincipalkey = %q", uuid.New().String(), uuid.New().String())

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointAzureRMDestroyed(azureRMResourceType),
		Steps: []resource.TestStep{
			{
				Config: hclAzureRMDataSource(name, "ServicePrincipal", credentials, azureRMLookupByID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(azureRMDataNode, "service_endpoint_name", name),
					resource.TestCheckResourceAttrSet(azureRMDataNode, "service_endpoint_id"),
					resource.TestCheckResourceAttr(azureRMDataNode, "service_endpoint_authentication_scheme", "ServicePrincipal"),
					resource.TestCheckResourceAttr(azureRMDataNode, "description", "described for the data source"),
				),
			},
		},
	})
}

func TestAccServiceEndpointAzureRM_dataSource_with_serviceEndpointName(t *testing.T) {
	name := testutils.GenerateResourceName()
	credentials := fmt.Sprintf("    serviceprincipalid  = %q\n    serviceprincipalkey = %q", uuid.New().String(), uuid.New().String())

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointAzureRMDestroyed(azureRMResourceType),
		Steps: []resource.TestStep{
			{
				Config: hclAzureRMDataSource(name, "ServicePrincipal", credentials, azureRMLookupByName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(azureRMDataNode, "service_endpoint_name", name),
					resource.TestCheckResourceAttrSet(azureRMDataNode, "service_endpoint_id"),
					resource.TestCheckResourceAttr(azureRMDataNode, "service_endpoint_authentication_scheme", "ServicePrincipal"),
					resource.TestCheckResourceAttr(azureRMDataNode, "description", "described for the data source"),
				),
			},
		},
	})
}

func TestAccServiceEndpointAzureRM_dataSource_with_WorkloadIdentityFederation(t *testing.T) {
	name := testutils.GenerateResourceName()
	credentials := fmt.Sprintf("    serviceprincipalid = %q", uuid.New().String())

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointAzureRMDestroyed(azureRMResourceType),
		Steps: []resource.TestStep{
			{
				Config: hclAzureRMDataSource(name, "WorkloadIdentityFederation", credentials, azureRMLookupByName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(azureRMDataNode, "service_endpoint_name", name),
					resource.TestCheckResourceAttrSet(azureRMDataNode, "service_endpoint_id"),
					resource.TestCheckResourceAttr(azureRMDataNode, "service_endpoint_authentication_scheme", "WorkloadIdentityFederation"),
					// A manual connection is issued by the tenant's Entra ID, an automatic one by vstoken; its subject is the federated-credential path.
					resource.TestMatchResourceAttr(azureRMDataNode, "workload_identity_federation_issuer", regexp.MustCompile(`^https://(login\.microsoftonline\.com|vstoken\.dev\.azure\.com)/[a-fA-F0-9-]{36}(/v2\.0)?$`)),
					resource.TestMatchResourceAttr(azureRMDataNode, "workload_identity_federation_subject", regexp.MustCompile(`^/eid1/c/pub/t/[A-Za-z0-9_-]+/a/[A-Za-z0-9_-]+/sc/[a-f0-9-]{36}/[a-f0-9-]{36}$`)),
				),
			},
		},
	})
}
