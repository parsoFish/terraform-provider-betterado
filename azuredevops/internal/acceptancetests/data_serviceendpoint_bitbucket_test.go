//go:build (all || data_serviceendpoint_bitbucket) && !exclude_data_serviceendpoint_bitbucket

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointBitbucketDataSource_withID(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	projectName := testutils.GenerateResourceName()

	tfNode := "data.betterado_serviceendpoint_bitbucket.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceServiceConnectionBitbucketWithID(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfNode, "service_endpoint_id"),
					resource.TestCheckResourceAttr(tfNode, "username", "username"),
					resource.TestCheckResourceAttr(tfNode, "description", "Managed by Terraform"),
				),
			},
		},
	})
}

func TestAccServiceEndpointBitbucketDataSource_withName(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	projectName := testutils.GenerateResourceName()

	tfNode := "data.betterado_serviceendpoint_bitbucket.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceServiceConnectionBitbucketWithName(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfNode, "service_endpoint_id"),
					resource.TestCheckResourceAttr(tfNode, "username", "username"),
					resource.TestCheckResourceAttr(tfNode, "description", "Managed by Terraform"),
				),
			},
		},
	})
}

func hclDataSourceServiceConnectionBitbucketWithID(projectName, serviceConnectionName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_bitbucket" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%s"
  username              = "username"
  password              = "password"
}

data "betterado_serviceendpoint_bitbucket" "test" {
  project_id          = betterado_project.test.id
  service_endpoint_id = betterado_serviceendpoint_bitbucket.test.id
}
`, projectName, serviceConnectionName)
}

func hclDataSourceServiceConnectionBitbucketWithName(projectName, serviceConnectionName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_bitbucket" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%s"
  username              = "username"
  password              = "password"
}

data "betterado_serviceendpoint_bitbucket" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = betterado_serviceendpoint_bitbucket.test.service_endpoint_name
}
`, projectName, serviceConnectionName)
}
