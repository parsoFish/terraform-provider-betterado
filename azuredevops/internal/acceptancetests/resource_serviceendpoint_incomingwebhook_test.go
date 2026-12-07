//go:build (all || resource_serviceendpoint_incomingwebhook) && !exclude_resource_serviceendpoint_incomingwebhook

package acceptancetests

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointIncomingWebhook_Basic(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_incomingwebhook"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointIncomingWebhookResource(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "webhook_name", "test_webhook_name"),
				),
			},
		},
	})
}

func TestAccServiceEndpointIncomingWebhook_Complete(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	webhookName := "test_webhook_name"
	secret := "hsdhj23r8/3aefh1!"
	httpHeader := "X-Header-Test"

	resourceType := "betterado_serviceendpoint_incomingwebhook"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointIncomingWebhookResourceComplete(serviceEndpointName, webhookName, secret, httpHeader, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "webhook_name", webhookName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "secret", secret),
					resource.TestCheckResourceAttr(tfSvcEpNode, "http_header", httpHeader),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
				),
			},
		},
	})
}

func TestAccServiceEndpointIncomingWebhook_update(t *testing.T) {
	serviceEndpointNameFirst := testutils.GenerateResourceName()
	webhookName := "test_webhook_name"

	description := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_incomingwebhook"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointIncomingWebhookResource(serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst), resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
				),
			},
			{
				Config: hclSvcEndpointIncomingWebhookResourceUpdate(webhookName, serviceEndpointNameSecond, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
				),
			},
		},
	})
}

func TestAccServiceEndpointIncomingWebhook_requiresImportErrorStep(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_incomingwebhook"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointIncomingWebhookResource(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointIncomingWebhookResourceRequiresImport(serviceEndpointName),
				ExpectError: svcEndpoint26RequiresImportError(serviceEndpointName),
			},
		},
	})
}

func hclSvcEndpointIncomingWebhookResource(serviceEndpointName string) string {
	return hclSvcEndpointIncomingWebhookResourceUpdate("test_webhook_name", serviceEndpointName, "description")
}

func hclSvcEndpointIncomingWebhookResourceUpdate(webhookName string, serviceEndpointName string, description string) string {
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_incomingwebhook" "test" {
  project_id            = data.betterado_project.project.id
  webhook_name          = "%s"
  secret                = "secret1!"
  http_header           = "X-Header"
  service_endpoint_name = "%s"
  description           = "%s"
}`, webhookName, serviceEndpointName, description)

	return fmt.Sprintf("%s\n%s", hclSvcEndpoint26SharedProject("project"), serviceEndpointResource)
}

func hclSvcEndpointIncomingWebhookResourceComplete(serviceEndpointName string, webhookName string, secret string, httpHeader string, description string) string {
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_incomingwebhook" "test" {
  project_id            = data.betterado_project.project.id
  service_endpoint_name = "%s"
  webhook_name          = "%s"
  secret                = "%s"
  http_header           = "%s"
  description           = "%s"
}`, serviceEndpointName, webhookName, secret, httpHeader, description)

	return fmt.Sprintf("%s\n%s", hclSvcEndpoint26SharedProject("project"), serviceEndpointResource)
}

func hclSvcEndpointIncomingWebhookResourceRequiresImport(serviceEndpointName string) string {
	template := hclSvcEndpointIncomingWebhookResource(serviceEndpointName)
	return fmt.Sprintf(`
	%s
resource "betterado_serviceendpoint_incomingwebhook" "import" {
  project_id            = betterado_serviceendpoint_incomingwebhook.test.project_id
  webhook_name          = "test_webhook_name"
  secret                = "hsdhj23r8/3aefh1!"
  http_header           = "X-Header-Test"
  service_endpoint_name = betterado_serviceendpoint_incomingwebhook.test.service_endpoint_name
  description           = betterado_serviceendpoint_incomingwebhook.test.description
}
	`, template)
}

// TestAccServiceEndpointIncomingWebhook_importAndDataSource covers import and
// the betterado_serviceendpoint_incomingwebhook data source in the shared
// fixture project: apply, idempotency, update, the data source by ID and by
// name, then import by project ID and by project name (the secret is
// write-only).
func TestAccServiceEndpointIncomingWebhook_importAndDataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_incomingwebhook"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointIncomingWebhookShared(name, "first") + hclSvcEndpointIncomingWebhookDataSources()
	updated := hclSvcEndpointIncomingWebhookShared(updatedName, "second") + hclSvcEndpointIncomingWebhookDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "webhook_name", "first-hook"),
					resource.TestCheckResourceAttr(node, "http_header", "X-First-Header"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "webhook_name", "first-hook"),
					resource.TestCheckResourceAttr(dsByID, "http_header", "X-First-Header"),
					resource.TestCheckResourceAttr(dsByID, "description", "first description"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "None"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					captureSvcEpEvidence("acceptance-resource-incomingwebhook", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "webhook_name", "second-hook"),
					resource.TestCheckResourceAttr(node, "http_header", "X-Second-Header"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "webhook_name", "second-hook"),
					resource.TestCheckResourceAttr(dsByID, "http_header", "X-Second-Header"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"secret"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"secret"},
			},
		},
	})
}

// hclSvcEndpointIncomingWebhookShared returns HCL for an Incoming WebHook
// endpoint in the shared fixture project; prefix varies every value that can
// be updated.
func hclSvcEndpointIncomingWebhookShared(serviceEndpointName, prefix string) string {
	return hclSvcEndpoint26SharedProject("test") + fmt.Sprintf(`
resource "betterado_serviceendpoint_incomingwebhook" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  webhook_name          = "%[2]s-hook"
  secret                = "not-a-real-secret"
  http_header           = "X-%[3]s-Header"
}
`, serviceEndpointName, prefix, strings.ToUpper(prefix[:1])+prefix[1:])
}

func hclSvcEndpointIncomingWebhookDataSources() string {
	return `
data "betterado_serviceendpoint_incomingwebhook" "by_id" {
  project_id          = betterado_serviceendpoint_incomingwebhook.test.project_id
  service_endpoint_id = betterado_serviceendpoint_incomingwebhook.test.id
}

data "betterado_serviceendpoint_incomingwebhook" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_incomingwebhook.test.service_endpoint_name
}
`
}
