//go:build (all || resource_servicehook_azure_service_bus_service_bus_topic_send) && !exclude_resource_servicehook_azure_service_bus_service_bus_topic_send

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const azureServiceBusTopicSendType = "betterado_servicehook_azure_service_bus_service_bus_topic_send"

func azureServiceBusTopicSendConfig(projectID, connection, topic string, bypass bool, resourceDetails, messages, detailed, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_azure_service_bus_service_bus_topic_send" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  %[9]s

  publisher_inputs = {
    projectId = %[1]q
    branch    = "refs/heads/main"
  }

  connection_string         = %[2]q
  topic_name                = %[3]q
  bypass_serializer         = %[4]t
  resource_details_to_send  = %[5]q
  messages_to_send          = %[6]q
  detailed_messages_to_send = %[7]q
  business_justification    = %[8]q
}
`, projectID, connection, topic, bypass, resourceDetails, messages, detailed, justification, statusLine)
}

// TestAccServicehookAzureServiceBusServiceBusTopicSend_basic covers create with
// every input set to a non-default value, read-back from the service,
// idempotency, an in-place update of every input, import, and destroy
// (servicehook-123). The service stores the subscription without connecting to
// the namespace, so a placeholder connection string does.
func TestAccServicehookAzureServiceBusServiceBusTopicSend_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	connection := servicehookConsumerActionServiceBusConnection(name)
	node := azureServiceBusTopicSendType + ".test"

	servicehookConsumerActionTest{
		resourceType: azureServiceBusTopicSendType,
		node:         node,
		consumer:     "azureServiceBus",
		action:       "serviceBusTopicSend",
		eventType:    "git.push",
		evidence:     "acceptance-resource-servicehook-azure-service-bus-topic-send",
		configA:      azureServiceBusTopicSendConfig(projectID, connection, name, true, "minimal", "text", "html", "feeds the build topic", ""),
		configB:      azureServiceBusTopicSendConfig(projectID, connection, name+"-b", false, "none", "markdown", "none", "feeds the second topic", "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "topic_name", name),
			resource.TestCheckResourceAttr(node, "bypass_serializer", "true"),
			resource.TestCheckResourceAttr(node, "resource_details_to_send", "minimal"),
			resource.TestCheckResourceAttr(node, "messages_to_send", "text"),
			resource.TestCheckResourceAttr(node, "detailed_messages_to_send", "html"),
			resource.TestCheckResourceAttr(node, "business_justification", "feeds the build topic"),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "topic_name", name+"-b"),
			resource.TestCheckResourceAttr(node, "bypass_serializer", "false"),
			resource.TestCheckResourceAttr(node, "resource_details_to_send", "none"),
			resource.TestCheckResourceAttr(node, "messages_to_send", "markdown"),
			resource.TestCheckResourceAttr(node, "detailed_messages_to_send", "none"),
			resource.TestCheckResourceAttr(node, "business_justification", "feeds the second topic"),
		},
		serviceA: map[string]string{
			"topicName": name, "messagesToSend": "text", "detailedMessagesToSend": "html", "resourceDetailsToSend": "minimal",
			"businessJustification": "feeds the build topic",
		},
		serviceB: map[string]string{
			"topicName": name + "-b", "messagesToSend": "markdown", "detailedMessagesToSend": "none", "resourceDetailsToSend": "none",
			"businessJustification": "feeds the second topic",
		},
		importKeys:   []string{"topic_name"},
		importIgnore: []string{"connection_string"},
	}.run(t)
}

// TestAccServicehookAzureServiceBusServiceBusTopicSend_defaults creates a
// subscription that sets only the required inputs, checks it is idempotent and
// imports it, then sets an option and removes it again.
func TestAccServicehookAzureServiceBusServiceBusTopicSend_defaults(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	connection := servicehookConsumerActionServiceBusConnection(name)
	node := azureServiceBusTopicSendType + ".test"

	minimal := fmt.Sprintf(`
resource %[1]q "test" {
  publisher_id      = "tfs"
  event_type        = "git.push"
  connection_string = %[3]q
  topic_name        = %[4]q
  publisher_inputs = {
    projectId = %[2]q
  }
}
`, azureServiceBusTopicSendType, projectID, connection, name)
	withOption := fmt.Sprintf(`
resource %[1]q "test" {
  publisher_id           = "tfs"
  event_type             = "git.push"
  connection_string      = %[3]q
  topic_name             = %[4]q
  messages_to_send       = "text"
  business_justification = "temporary"
  publisher_inputs = {
    projectId = %[2]q
  }
}
`, azureServiceBusTopicSendType, projectID, connection, name)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookConsumerActionDestroyed(azureServiceBusTopicSendType),
		Steps: []resource.TestStep{
			{
				Config: minimal,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "topic_name", name),
					resource.TestCheckNoResourceAttr(node, "messages_to_send"),
					resource.TestCheckNoResourceAttr(node, "business_justification"),
				),
			},
			{Config: minimal, PlanOnly: true, ExpectNonEmptyPlan: false},
			servicehookConsumerActionImportStep(node, []string{"topic_name"}, "connection_string"),
			{
				Config: withOption,
				Check:  resource.TestCheckResourceAttr(node, "messages_to_send", "text"),
			},
			{Config: minimal, Check: resource.TestCheckNoResourceAttr(node, "messages_to_send")},
			{Config: minimal, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccServicehookAzureServiceBusServiceBusTopicSend_releaseHost creates a
// subscription for a publisher of the release host (rm), which has to go to
// that host, and imports it: the import has to find it there.
func TestAccServicehookAzureServiceBusServiceBusTopicSend_releaseHost(t *testing.T) {
	name := testutils.GenerateResourceName()
	connection := servicehookConsumerActionServiceBusConnection(name)
	node := azureServiceBusTopicSendType + ".release"

	config := fmt.Sprintf(`
resource %[1]q "release" {
  publisher_id      = "rm"
  event_type        = "ms.vss-release.release-created-event"
  connection_string = %[2]q
  topic_name        = %[3]q
}
`, azureServiceBusTopicSendType, connection, name)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookConsumerActionDestroyed(azureServiceBusTopicSendType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "publisher_id", "rm"),
					checkServicehookConsumerActionOnService(node, "azureServiceBus", "serviceBusTopicSend", "ms.vss-release.release-created-event",
						"enabled", map[string]string{"topicName": name}),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: node, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"connection_string", "publisher_inputs"}},
		},
	})
}

// TestAccServicehookAzureServiceBusServiceBusTopicSend_planValidation covers
// the plan-time rejection of a topic name the service would reject and of a
// message mode it does not know.
func TestAccServicehookAzureServiceBusServiceBusTopicSend_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_servicehook_azure_service_bus_service_bus_topic_send" "test" {
  publisher_id      = "tfs"
  event_type        = "git.push"
  connection_string = "Endpoint=sb://example.servicebus.windows.net/"
  topic_name        = "-not-a-valid-name"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)start and end with a letter or number`),
			},
			{
				Config: `
resource "betterado_servicehook_azure_service_bus_service_bus_topic_send" "test" {
  publisher_id      = "tfs"
  event_type        = "git.push"
  connection_string = "Endpoint=sb://example.servicebus.windows.net/"
  topic_name        = "topic"
  messages_to_send  = "rtf"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)messages_to_send`),
			},
		},
	})
}
