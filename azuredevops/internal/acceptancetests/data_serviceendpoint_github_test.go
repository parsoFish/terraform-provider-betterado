package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointGitHub_dataSource_with_serviceEndpointID(t *testing.T) {
	serviceEndpointGitHubName := testutils.GenerateResourceName()
	projectName := testutils.GenerateResourceName()
	createServiceEndpointGitHubWithServiceEndpointIDData := fmt.Sprintf(
		"%s\n%s",
		testutils.HclServiceEndpointGitHubResource(projectName, serviceEndpointGitHubName),
		testutils.HclServiceEndpointGitHubDataSourceWithServiceEndpointID(),
	)

	tfNode := "data.betterado_serviceendpoint_github.serviceendpoint"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: createServiceEndpointGitHubWithServiceEndpointIDData,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "service_endpoint_name", serviceEndpointGitHubName),
					resource.TestCheckResourceAttrSet(tfNode, "service_endpoint_id"),
				),
			},
		},
	})
}

func TestAccServiceEndpointGitHub_dataSource_with_serviceEndpointName_DataSource(t *testing.T) {
	serviceEndpointGitHubName := testutils.GenerateResourceName()
	projectName := testutils.GenerateResourceName()
	createServiceEndpointGitHubWithServiceEndpointNameData := fmt.Sprintf(
		"%s\n%s",
		testutils.HclServiceEndpointGitHubResource(projectName, serviceEndpointGitHubName),
		testutils.HclServiceEndpointGitHubDataSourceWithServiceEndpointName(serviceEndpointGitHubName),
	)

	tfNode := "data.betterado_serviceendpoint_github.serviceendpoint"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: createServiceEndpointGitHubWithServiceEndpointNameData,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "service_endpoint_name", serviceEndpointGitHubName),
					resource.TestCheckResourceAttrSet(tfNode, "service_endpoint_id"),
				),
			},
		},
	})
}
