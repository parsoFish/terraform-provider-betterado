//go:build (all || resource_connected_service) && !exclude_resource_connected_service

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func connectedServiceDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// connectedServiceProjectEnv names a disposable project for the connected
// service test. Azure DevOps serves no DELETE for a connected service, so what
// the test creates stays in the project until the project is deleted: the test
// must not run in the shared fixture project.
const connectedServiceProjectEnv = "AZDO_TEST_CONNECTED_SERVICE_PROJECT"

// TestAccConnectedService_basic needs a disposable project (see
// connectedServiceProjectEnv) and skips without one.
func TestAccConnectedService_basic(t *testing.T) {
	projectName := os.Getenv(connectedServiceProjectEnv)
	if projectName == "" {
		t.Skip(connectedServiceProjectEnv + " not set: a connected service cannot be deleted, so it must not be created in the shared fixture project")
	}
	name := testutils.GenerateResourceName()
	tf := "betterado_connected_service.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclConnectedService(projectName, name, "first description"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "name", name),
					resource.TestCheckResourceAttr(tf, "kind", "custom"),
					resource.TestCheckResourceAttr(tf, "friendly_name", name+"-friendly"),
					resource.TestCheckResourceAttr(tf, "description", "first description"),
					resource.TestCheckResourceAttr(tf, "service_uri", "https://example.invalid/service"),
					resource.TestCheckResourceAttrPair(tf, "id", "data.betterado_connected_services.test", "services.0.name"),
					checkConnectedServiceLive(tf, "first description"),
				),
			},
			{
				Config:   hclConnectedService(projectName, name, "first description"),
				PlanOnly: true,
			},
			// No update route: a changed description replaces the service.
			{
				Config: hclConnectedService(projectName, name, "second description"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "description", "second description"),
					checkConnectedServiceLive(tf, "second description"),
				),
			},
			{
				ResourceName:            tf,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"credentials_xml"},
			},
		},
	})
}

func checkConnectedServiceLive(tfNode, wantDescription string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := connectedServiceDirectClient()
		if err != nil {
			return err
		}
		got, err := clients.CoreClient.GetConnectedServiceDetails(context.Background(), adocore.GetConnectedServiceDetailsArgs{
			ProjectId: converter.String(rs.Primary.Attributes["project_id"]),
			Name:      converter.String(rs.Primary.Attributes["name"]),
		})
		if err != nil {
			return fmt.Errorf("reading the connected service: %w", err)
		}
		if got == nil || got.ConnectedServiceMetaData == nil || got.ConnectedServiceMetaData.Description == nil ||
			*got.ConnectedServiceMetaData.Description != wantDescription {
			return fmt.Errorf("live connected service is %+v, want description %q", got, wantDescription)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-resource-connected-service",
			fmt.Sprintf("%s/_apis/projects/%s/connectedServices/%s?api-version=7.1-preview.1", orgURL, rs.Primary.Attributes["project_id"], rs.Primary.Attributes["name"]), got)
		return nil
	}
}

func hclConnectedService(projectName, name, description string) string {
	return fmt.Sprintf(`
data "betterado_project" "disposable" {
  name = %[1]q
}

resource "betterado_connected_service" "test" {
  project_id      = data.betterado_project.disposable.id
  name            = %[2]q
  kind            = "custom"
  friendly_name   = "%[2]s-friendly"
  description     = %[3]q
  service_uri     = "https://example.invalid/service"
  credentials_xml = "<Credentials><Value>placeholder</Value></Credentials>"
}

data "betterado_connected_services" "test" {
  project_id = betterado_connected_service.test.project_id
  kind       = "custom"
}
`, projectName, name, description)
}
