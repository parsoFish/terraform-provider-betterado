//go:build (all || data_serviceendpoint_github) && !exclude_data_serviceendpoint_github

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
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{"AZDO_GITHUB_SERVICE_CONNECTION_PAT"}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointGitHubDestroyed("betterado_serviceendpoint_github"),
		Steps: []resource.TestStep{
			{
				Config: createServiceEndpointGitHubWithServiceEndpointIDData,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "service_endpoint_name", serviceEndpointGitHubName),
					resource.TestCheckResourceAttrSet(tfNode, "service_endpoint_id"),
					resource.TestCheckResourceAttr(tfNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfNode, "authorization.scheme", "Token"),
					resource.TestCheckNoResourceAttr(tfNode, "oauth_configuration_id"),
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
		PreCheck:                 func() { testutils.PreCheck(t, &[]string{"AZDO_GITHUB_SERVICE_CONNECTION_PAT"}) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointGitHubDestroyed("betterado_serviceendpoint_github"),
		Steps: []resource.TestStep{
			{
				Config: createServiceEndpointGitHubWithServiceEndpointNameData,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "service_endpoint_name", serviceEndpointGitHubName),
					resource.TestCheckResourceAttrSet(tfNode, "service_endpoint_id"),
					resource.TestCheckResourceAttr(tfNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfNode, "authorization.scheme", "Token"),
				),
			},
		},
	})
}

// TestAccServiceEndpointGitHub_dataSource_oauthConfiguration reads back the
// non-secret value of an OAuth endpoint, with a description that is not the
// default.
func TestAccServiceEndpointGitHub_dataSource_oauthConfiguration(t *testing.T) {
	name := testutils.GenerateResourceName()
	config := fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_github" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "read by the data source"

  auth_oauth {
    oauth_configuration_id = %[2]q
  }
}

data "betterado_serviceendpoint_github" "test" {
  project_id          = data.betterado_project.test.id
  service_endpoint_id = betterado_serviceendpoint_github.test.id
}
`, name, "oauth-config-ds", SharedFixtureProjectName)

	tfNode := "data.betterado_serviceendpoint_github.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			preCheckGitRepositoryWithEnvVars(t, []string{"AZDO_GITHUB_SERVICE_CONNECTION_PAT"})
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointGitHubDestroyed("betterado_serviceendpoint_github"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(tfNode, "description", "read by the data source"),
					resource.TestCheckResourceAttr(tfNode, "oauth_configuration_id", "oauth-config-ds"),
					resource.TestCheckResourceAttr(tfNode, "authorization.scheme", "OAuth2"),
				),
			},
		},
	})
}
