//go:build (all || resource_serviceendpoint_oci_terraform) && !exclude_resource_serviceendpoint_oci_terraform

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// se28OCITerraformFixedURL is the server URL the endpoint type declares; the
// service assigns it whatever the configuration says.
const se28OCITerraformFixedURL = "https://www.oracle.com/cloud/sign-in.html"

// TestAccServiceEndpointOCITerraform_complete covers the OCI for Terraform service connection and
// its data source in the shared fixture project: apply, idempotency, update,
// the data source by ID and by name, then import by project ID and by project
// name (the private key is write-only).
func TestAccServiceEndpointOCITerraform_complete(t *testing.T) {
	se28RequireEndpointType(t, "OracleCloudInfrastructureServiceEndpoint")
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_oci_terraform"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointOCITerraformShared(name, "first", "us-ashburn-1")
	updated := hclSvcEndpointOCITerraformShared(updatedName, "second", "eu-frankfurt-1") + hclSvcEndpointOCITerraformDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             se28CheckEndpointGone(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "url", se28OCITerraformFixedURL),
					resource.TestCheckResourceAttr(node, "user", "ocid1.user.oc1..first"),
					resource.TestCheckResourceAttr(node, "tenancy", "ocid1.tenancy.oc1..first"),
					resource.TestCheckResourceAttr(node, "region", "us-ashburn-1"),
					resource.TestCheckResourceAttr(node, "fingerprint", "aa:bb:cc:dd:first"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "None"),
					resource.TestCheckResourceAttrSet(node, "id"),
					se28CaptureEndpointEvidence("acceptance-resource-serviceendpoint-oci-terraform", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "url", se28OCITerraformFixedURL),
					resource.TestCheckResourceAttr(node, "user", "ocid1.user.oc1..second"),
					resource.TestCheckResourceAttr(node, "tenancy", "ocid1.tenancy.oc1..second"),
					resource.TestCheckResourceAttr(node, "region", "eu-frankfurt-1"),
					resource.TestCheckResourceAttr(node, "fingerprint", "aa:bb:cc:dd:second"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "url", se28OCITerraformFixedURL),
					resource.TestCheckResourceAttr(dsByID, "user", "ocid1.user.oc1..second"),
					resource.TestCheckResourceAttr(dsByID, "tenancy", "ocid1.tenancy.oc1..second"),
					resource.TestCheckResourceAttr(dsByID, "region", "eu-frankfurt-1"),
					resource.TestCheckResourceAttr(dsByID, "fingerprint", "aa:bb:cc:dd:second"),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "None"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "region", "eu-frankfurt-1"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       se28EndpointImportID(node),
				ImportStateVerifyIgnore: []string{"private_key"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       se28EndpointImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"private_key"},
			},
		},
	})
}

// hclSvcEndpointOCITerraformShared returns HCL for a OCITerraform endpoint in the shared
// fixture project; prefix varies every value that can be updated.
func hclSvcEndpointOCITerraformShared(serviceEndpointName, prefix, region string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_oci_terraform" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  user                  = "ocid1.user.oc1..%[2]s"
  tenancy               = "ocid1.tenancy.oc1..%[2]s"
  region                = %[4]q
  fingerprint           = "aa:bb:cc:dd:%[2]s"
  private_key           = "not-a-real-private-key-%[2]s"
}
`, serviceEndpointName, prefix, SharedFixtureProjectName, region)
}

func hclSvcEndpointOCITerraformDataSources() string {
	return `
data "betterado_serviceendpoint_oci_terraform" "by_id" {
  project_id          = betterado_serviceendpoint_oci_terraform.test.project_id
  service_endpoint_id = betterado_serviceendpoint_oci_terraform.test.id
}

data "betterado_serviceendpoint_oci_terraform" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_oci_terraform.test.service_endpoint_name
}
`
}
