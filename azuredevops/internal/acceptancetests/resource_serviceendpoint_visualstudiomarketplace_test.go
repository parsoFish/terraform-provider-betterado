package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointVisualStudioMarketplace_basicToken(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpMarketplaceExtensionEnv, "TFSMarketplacePublishing")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_visualstudiomarketplace"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointVisualStudioMarketplaceResourceBasicToken(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://marketplace.com"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authentication_token.#", "1"),
				),
			},
		},
	})
}

func TestAccServiceEndpointVisualStudioMarketplace_basicUsernamePassword(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpMarketplaceExtensionEnv, "TFSMarketplacePublishing")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_visualstudiomarketplace"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointVisualStudioMarketplaceResourceBasicUsernamePasword(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://marketplace.com"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authentication_basic.#", "1"),
				),
			},
		},
	})
}

func TestAccServiceEndpointVisualStudioMarketplace_update(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpMarketplaceExtensionEnv, "TFSMarketplacePublishing")
	serviceEndpointNameFirst := testutils.GenerateResourceName()

	description := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_visualstudiomarketplace"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointVisualStudioMarketplaceResourceBasicToken(serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst), resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://marketplace.com"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authentication_token.#", "1"),
				),
			},
			{
				Config: hclSvcEndpointVisualStudioMarketplaceResourceUpdate(serviceEndpointNameSecond, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://marketplace.com/update"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authentication_token.#", "1"),
				),
			},
		},
	})
}

func TestAccServiceEndpointVisualStudioMarketplace_requiresImportErrorStep(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpMarketplaceExtensionEnv, "TFSMarketplacePublishing")
	serviceEndpointName := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_visualstudiomarketplace"
	tfSvcEpNode := resourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointVisualStudioMarketplaceResourceBasicToken(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointVisualStudioMarketplaceResourceRequiresImport(serviceEndpointName),
				ExpectError: testutils.RequiresImportError(serviceEndpointName),
			},
		},
	})
}

func hclSvcEndpointVisualStudioMarketplaceResourceBasicToken(serviceEndpointName string) string {
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_visualstudiomarketplace" "test" {
  project_id            = data.betterado_project.project.id
  service_endpoint_name = "%s"
  url                   = "https://marketplace.com"
  authentication_token {
    token = "token"
  }
}`, hclSvcEndpoint23SharedProject(), serviceEndpointName)
}

func hclSvcEndpointVisualStudioMarketplaceResourceBasicUsernamePasword(serviceEndpointName string) string {
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_visualstudiomarketplace" "test" {
  project_id            = data.betterado_project.project.id
  service_endpoint_name = "%s"
  url                   = "https://marketplace.com"
  authentication_basic {
    username = "uname"
    password = "pwd"
  }
}`, hclSvcEndpoint23SharedProject(), serviceEndpointName)
}

func hclSvcEndpointVisualStudioMarketplaceResourceUpdate(serviceEndpointName string, description string) string {
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_visualstudiomarketplace" "test" {
  project_id            = data.betterado_project.project.id
  service_endpoint_name = "%s"
  description           = "%s"
  url                   = "https://marketplace.com/update"
  authentication_token {
    token = "tokenupdate"
  }
}`, hclSvcEndpoint23SharedProject(), serviceEndpointName, description)
}

func hclSvcEndpointVisualStudioMarketplaceResourceRequiresImport(serviceEndpointName string) string {
	template := hclSvcEndpointVisualStudioMarketplaceResourceBasicToken(serviceEndpointName)
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_visualstudiomarketplace" "import" {
  project_id            = betterado_serviceendpoint_visualstudiomarketplace.test.project_id
  service_endpoint_name = betterado_serviceendpoint_visualstudiomarketplace.test.service_endpoint_name
  description           = betterado_serviceendpoint_visualstudiomarketplace.test.description
  url                   = betterado_serviceendpoint_visualstudiomarketplace.test.url
  authentication_token {
    token = betterado_serviceendpoint_visualstudiomarketplace.test.authentication_token.0.token
  }
}
`, template)
}

// svcEpMarketplaceExtensionEnv names the variable an operator sets when the
// Visual Studio Marketplace publishing extension (endpoint type
// TFSMarketplacePublishing) is installed in the organisation under test.
const svcEpMarketplaceExtensionEnv = "AZDO_TEST_MARKETPLACE_PUBLISHING_EXTENSION"

// TestAccServiceEndpointVisualStudioMarketplace_importAndDataSource covers
// import and the betterado_serviceendpoint_visualstudiomarketplace data source
// in the shared fixture project: apply, idempotency, update, the data source by
// ID and by name, then import by project ID and by project name (the token is
// write-only).
func TestAccServiceEndpointVisualStudioMarketplace_importAndDataSource(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpMarketplaceExtensionEnv, "TFSMarketplacePublishing")

	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_visualstudiomarketplace"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointVisualStudioMarketplaceShared(name, "first")
	updated := hclSvcEndpointVisualStudioMarketplaceShared(updatedName, "second") + hclSvcEndpointVisualStudioMarketplaceDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "url", "https://first.marketplace.example.com"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
					captureSvcEpEvidence("acceptance-resource-visualstudiomarketplace", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "url", "https://second.marketplace.example.com"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "url", "https://second.marketplace.example.com"),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "url", "https://second.marketplace.example.com"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"authentication_token", "authentication_basic"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"authentication_token", "authentication_basic"},
			},
		},
	})
}

// hclSvcEndpointVisualStudioMarketplaceShared returns HCL for a marketplace
// publishing endpoint in the shared fixture project; prefix varies every value
// that can be updated.
func hclSvcEndpointVisualStudioMarketplaceShared(serviceEndpointName, prefix string) string {
	return hclSvcEndpoint23SharedProject() + fmt.Sprintf(`

resource "betterado_serviceendpoint_visualstudiomarketplace" "test" {
  project_id            = data.betterado_project.project.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  url                   = "https://%[2]s.marketplace.example.com"
  authentication_token {
    token = "not-a-real-token-%[2]s"
  }
}
`, serviceEndpointName, prefix)
}

func hclSvcEndpointVisualStudioMarketplaceDataSources() string {
	return `
data "betterado_serviceendpoint_visualstudiomarketplace" "by_id" {
  project_id          = betterado_serviceendpoint_visualstudiomarketplace.test.project_id
  service_endpoint_id = betterado_serviceendpoint_visualstudiomarketplace.test.id
}

data "betterado_serviceendpoint_visualstudiomarketplace" "by_name" {
  project_id            = data.betterado_project.project.name
  service_endpoint_name = betterado_serviceendpoint_visualstudiomarketplace.test.service_endpoint_name
}
`
}
