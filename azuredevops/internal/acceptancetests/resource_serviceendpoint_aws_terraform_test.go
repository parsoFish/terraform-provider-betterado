//go:build (all || resource_serviceendpoint_aws_terraform) && !exclude_resource_serviceendpoint_aws_terraform

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServiceEndpointAwsTerraform_importAndDataSource covers the resource and
// its data source in the shared fixture project: apply, idempotency, update
// (rename, access key, region, description), the data source by ID and by name,
// then import by project ID and by project name (the secret access key is
// write-only). The endpoint type is contributed by a marketplace extension, so
// the test skips in an organisation that does not serve it.
func TestAccServiceEndpointAwsTerraform_importAndDataSource(t *testing.T) {
	requireSvcEp27EndpointType(t, "AWSServiceEndpoint")

	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_aws_terraform"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointAwsTerraformShared(name, "first", "us-east-1")
	updated := hclSvcEndpointAwsTerraformShared(updatedName, "second", "eu-west-2") + hclSvcEndpointAwsTerraformDataSources()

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
					resource.TestCheckResourceAttr(node, "access_key_id", "first-AKIAEXAMPLE"),
					resource.TestCheckResourceAttr(node, "region", "us-east-1"),
					resource.TestCheckResourceAttr(node, "url", "https://s3.amazonaws.com/"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "UsernamePassword"),
					captureSvcEpEvidence("acceptance-resource-serviceendpoint-aws-terraform", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttr(node, "access_key_id", "second-AKIAEXAMPLE"),
					resource.TestCheckResourceAttr(node, "region", "eu-west-2"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "access_key_id", "second-AKIAEXAMPLE"),
					resource.TestCheckResourceAttr(dsByID, "region", "eu-west-2"),
					resource.TestCheckResourceAttr(dsByID, "url", "https://s3.amazonaws.com/"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "region", "eu-west-2"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"secret_access_key"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"secret_access_key"},
			},
		},
	})
}

// hclSvcEndpointAwsTerraformShared returns HCL for an AWS for Terraform
// endpoint in the shared fixture project; prefix varies every value that can be
// updated.
func hclSvcEndpointAwsTerraformShared(serviceEndpointName, prefix, region string) string {
	return hclSvcEp27SharedProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_aws_terraform" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  access_key_id         = "%[2]s-AKIAEXAMPLE"
  secret_access_key     = "%[2]s-not-a-real-secret"
  region                = %[3]q
}
`, serviceEndpointName, prefix, region)
}

func hclSvcEndpointAwsTerraformDataSources() string {
	return `
data "betterado_serviceendpoint_aws_terraform" "by_id" {
  project_id          = betterado_serviceendpoint_aws_terraform.test.project_id
  service_endpoint_id = betterado_serviceendpoint_aws_terraform.test.id
}

data "betterado_serviceendpoint_aws_terraform" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_aws_terraform.test.service_endpoint_name
}
`
}
