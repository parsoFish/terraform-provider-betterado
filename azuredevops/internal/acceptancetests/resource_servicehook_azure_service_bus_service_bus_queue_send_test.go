//go:build (all || resource_servicehook_azure_service_bus_service_bus_queue_send) && !exclude_resource_servicehook_azure_service_bus_service_bus_queue_send

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const azureServiceBusQueueSendType = "betterado_servicehook_azure_service_bus_service_bus_queue_send"

func azureServiceBusQueueSendConfig(projectID, connection, queue string, bypass bool, resourceDetails, messages, detailed, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_azure_service_bus_service_bus_queue_send" "test" {
  publisher_id = "tfs"
  event_type   = "build.complete"
  %[8]s

  publisher_inputs = {
    projectId = %[1]q
  }

  connection_string         = %[2]q
  queue_name                = %[3]q
  bypass_serializer         = %[4]t
  resource_details_to_send  = %[5]q
  messages_to_send          = %[6]q
  detailed_messages_to_send = %[7]q
}
`, projectID, connection, queue, bypass, resourceDetails, messages, detailed, statusLine)
}

// TestAccServicehookAzureServiceBusServiceBusQueueSend_basic covers create,
// read-back from the service, idempotency, an in-place update of every input,
// import, and destroy (servicehook-122). The service stores the subscription
// without connecting to the namespace, so a placeholder connection string does.
func TestAccServicehookAzureServiceBusServiceBusQueueSend_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	connection := servicehookConsumerActionServiceBusConnection(name)
	node := azureServiceBusQueueSendType + ".test"

	servicehookConsumerActionTest{
		resourceType: azureServiceBusQueueSendType,
		node:         node,
		consumer:     "azureServiceBus",
		action:       "serviceBusQueueSend",
		eventType:    "build.complete",
		evidence:     "acceptance-resource-servicehook-azure-service-bus-queue-send",
		configA:      azureServiceBusQueueSendConfig(projectID, connection, name, true, "minimal", "text", "html", ""),
		configB:      azureServiceBusQueueSendConfig(projectID, connection, name+"-b", false, "none", "markdown", "none", "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "queue_name", name),
			resource.TestCheckResourceAttr(node, "bypass_serializer", "true"),
			resource.TestCheckResourceAttr(node, "resource_details_to_send", "minimal"),
			resource.TestCheckResourceAttr(node, "messages_to_send", "text"),
			resource.TestCheckResourceAttr(node, "detailed_messages_to_send", "html"),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "queue_name", name+"-b"),
			resource.TestCheckResourceAttr(node, "bypass_serializer", "false"),
			resource.TestCheckResourceAttr(node, "resource_details_to_send", "none"),
			resource.TestCheckResourceAttr(node, "messages_to_send", "markdown"),
			resource.TestCheckResourceAttr(node, "detailed_messages_to_send", "none"),
		},
		serviceA:     map[string]string{"queueName": name, "messagesToSend": "text", "detailedMessagesToSend": "html", "resourceDetailsToSend": "minimal"},
		serviceB:     map[string]string{"queueName": name + "-b", "messagesToSend": "markdown", "detailedMessagesToSend": "none", "resourceDetailsToSend": "none"},
		importKeys:   []string{"queue_name"},
		importIgnore: []string{"connection_string"},
	}.run(t)
}

// TestAccServicehookAzureServiceBusServiceBusQueueSend_planValidation covers
// the plan-time rejection of a queue name the service would reject and of a
// message mode it does not know.
func TestAccServicehookAzureServiceBusServiceBusQueueSend_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_servicehook_azure_service_bus_service_bus_queue_send" "test" {
  publisher_id      = "tfs"
  event_type        = "build.complete"
  connection_string = "Endpoint=sb://example.servicebus.windows.net/"
  queue_name        = "-not-a-valid-name"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)start and end with a letter or number`),
			},
			{
				Config: `
resource "betterado_servicehook_azure_service_bus_service_bus_queue_send" "test" {
  publisher_id      = "tfs"
  event_type        = "build.complete"
  connection_string = "Endpoint=sb://example.servicebus.windows.net/"
  queue_name        = "queue"
  messages_to_send  = "rtf"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)messages_to_send`),
			},
		},
	})
}
