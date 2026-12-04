//go:build (all || resource_serviceendpoint_azuredevops_workload_identity) && !exclude_resource_serviceendpoint_azuredevops_workload_identity

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The workload identity must exist in the operator's Microsoft Entra tenant
// (an app registration or a user-assigned managed identity, with a federated
// credential for the service connection), so the test runs only where the
// operator names one.
const (
	svcEpWorkloadIdentityObjectIDEnv = "AZDO_TEST_WORKLOAD_IDENTITY_OBJECT_ID"
	svcEpWorkloadIdentityClientIDEnv = "AZDO_TEST_WORKLOAD_IDENTITY_CLIENT_ID"
	svcEpWorkloadIdentityTenantIDEnv = "AZDO_TEST_WORKLOAD_IDENTITY_TENANT_ID"
)

// TestAccServiceEndpointAzureDevOpsWorkloadIdentity_importAndDataSource covers
// the resource and its data source in the shared fixture project: apply,
// idempotency, update (rename, description), the data source by ID and by name,
// then import by project ID and by project name. Nothing the resource holds is
// a secret, so import verifies every attribute.
func TestAccServiceEndpointAzureDevOpsWorkloadIdentity_importAndDataSource(t *testing.T) {
	objectID := os.Getenv(svcEpWorkloadIdentityObjectIDEnv)
	clientID := os.Getenv(svcEpWorkloadIdentityClientIDEnv)
	tenantID := os.Getenv(svcEpWorkloadIdentityTenantIDEnv)
	if objectID == "" || clientID == "" || tenantID == "" {
		t.Skipf("a workload identity in a Microsoft Entra tenant is needed: %s, %s and %s not set",
			svcEpWorkloadIdentityObjectIDEnv, svcEpWorkloadIdentityClientIDEnv, svcEpWorkloadIdentityTenantIDEnv)
	}

	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_azuredevops_workload_identity"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointWorkloadIdentityShared(name, "first", objectID, clientID, tenantID)
	updated := hclSvcEndpointWorkloadIdentityShared(updatedName, "second", objectID, clientID, tenantID) + hclSvcEndpointWorkloadIdentityDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "url", "https://dev.azure.com/"),
					resource.TestCheckResourceAttr(node, "object_id", objectID),
					resource.TestCheckResourceAttr(node, "service_principal_id", clientID),
					resource.TestCheckResourceAttr(node, "tenant_id", tenantID),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "WorkloadIdentityFederation"),
					resource.TestCheckResourceAttrSet(node, "workload_identity_federation_issuer"),
					resource.TestCheckResourceAttrSet(node, "workload_identity_federation_subject"),
					captureSvcEpEvidence("acceptance-resource-serviceendpoint-azuredevops-workload-identity", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "object_id", objectID),
					resource.TestCheckResourceAttr(dsByID, "service_principal_id", clientID),
					resource.TestCheckResourceAttr(dsByID, "tenant_id", tenantID),
					resource.TestCheckResourceAttrPair(dsByID, "workload_identity_federation_issuer", node, "workload_identity_federation_issuer"),
					resource.TestCheckResourceAttrPair(dsByID, "workload_identity_federation_subject", node, "workload_identity_federation_subject"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "WorkloadIdentityFederation"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: svcEpImportID(node),
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: svcEpImportIDByProjectName(node),
			},
		},
	})
}

// hclSvcEndpointWorkloadIdentityShared returns HCL for a workload identity
// endpoint in the shared fixture project; prefix varies every value that can be
// updated.
func hclSvcEndpointWorkloadIdentityShared(serviceEndpointName, prefix, objectID, clientID, tenantID string) string {
	return hclSvcEp27SharedProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_azuredevops_workload_identity" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  object_id             = %[3]q
  service_principal_id  = %[4]q
  tenant_id             = %[5]q
}
`, serviceEndpointName, prefix, objectID, clientID, tenantID)
}

func hclSvcEndpointWorkloadIdentityDataSources() string {
	return `
data "betterado_serviceendpoint_azuredevops_workload_identity" "by_id" {
  project_id          = betterado_serviceendpoint_azuredevops_workload_identity.test.project_id
  service_endpoint_id = betterado_serviceendpoint_azuredevops_workload_identity.test.id
}

data "betterado_serviceendpoint_azuredevops_workload_identity" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_azuredevops_workload_identity.test.service_endpoint_name
}
`
}
