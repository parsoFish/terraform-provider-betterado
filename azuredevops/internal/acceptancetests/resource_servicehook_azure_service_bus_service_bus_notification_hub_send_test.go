//go:build (all || resource_servicehook_azure_service_bus_service_bus_notification_hub_send) && !exclude_resource_servicehook_azure_service_bus_service_bus_notification_hub_send

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const azureServiceBusNotificationHubSendType = "betterado_servicehook_azure_service_bus_service_bus_notification_hub_send"

func azureServiceBusNotificationHubSendConfig(projectID, connection, hub, tags, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_azure_service_bus_service_bus_notification_hub_send" "test" {
  publisher_id = "tfs"
  event_type   = "build.complete"
  %[6]s

  publisher_inputs = {
    projectId = %[1]q
  }

  connection_string      = %[2]q
  notification_hub_name  = %[3]q
  tags_expression        = %[4]q
  business_justification = %[5]q
}
`, projectID, connection, hub, tags, justification, statusLine)
}

// TestAccServicehookAzureServiceBusServiceBusNotificationHubSend_basic covers
// create, read-back from the service, idempotency, an in-place update, import,
// and destroy (servicehook-121). The service stores the subscription without
// connecting to the namespace or checking that the hub exists, so a placeholder
// connection string and hub name do.
func TestAccServicehookAzureServiceBusServiceBusNotificationHubSend_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	connection := servicehookConsumerActionServiceBusConnection(name)
	hub := os.Getenv(servicehookServiceBusNotificationHubEnv)
	if hub == "" {
		hub = "hub-" + name
	}
	node := azureServiceBusNotificationHubSendType + ".test"

	servicehookConsumerActionTest{
		resourceType: azureServiceBusNotificationHubSendType,
		node:         node,
		consumer:     "azureServiceBus",
		action:       "serviceBusNotificationHubSend",
		eventType:    "build.complete",
		evidence:     "acceptance-resource-servicehook-azure-service-bus-notification-hub-send",
		configA:      azureServiceBusNotificationHubSendConfig(projectID, connection, hub, "release || hotfix", "first "+name, ""),
		configB:      azureServiceBusNotificationHubSendConfig(projectID, connection, hub, "(alpha || beta) && !draft", "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "notification_hub_name", hub),
			resource.TestCheckResourceAttr(node, "tags_expression", "release || hotfix"),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "tags_expression", "(alpha || beta) && !draft"),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA:     map[string]string{"notificationHubName": hub, "tagsExpression": "release || hotfix", "businessJustification": "first " + name},
		serviceB:     map[string]string{"notificationHubName": hub, "tagsExpression": "(alpha || beta) && !draft", "businessJustification": "second " + name},
		importKeys:   []string{"notification_hub_name", "tags_expression"},
		importIgnore: []string{"connection_string"},
	}.run(t)
}

// TestAccServicehookAzureServiceBusServiceBusNotificationHubSend_planValidation
// covers the plan-time rejection of a tag expression the service would reject.
func TestAccServicehookAzureServiceBusServiceBusNotificationHubSend_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{{
			Config: `
resource "betterado_servicehook_azure_service_bus_service_bus_notification_hub_send" "test" {
  publisher_id          = "tfs"
  event_type            = "build.complete"
  connection_string     = "Endpoint=sb://example.servicebus.windows.net/"
  notification_hub_name = "hub"
  tags_expression       = "A &&"
}
`,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)not a valid tag expression`),
		}},
	})
}
