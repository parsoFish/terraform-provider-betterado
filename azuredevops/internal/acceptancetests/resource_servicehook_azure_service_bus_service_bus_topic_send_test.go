//go:build (all || resource_servicehook_azure_service_bus_service_bus_topic_send) && !exclude_resource_servicehook_azure_service_bus_service_bus_topic_send

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	serviceBusType = "betterado_servicehook_azure_service_bus_service_bus_topic_send"

	// A syntactically valid SAS connection string for a namespace that does not
	// exist: the service accepts it at create.
	serviceBusConnection = "Endpoint=sb://example-namespace.servicebus.windows.net/;SharedAccessKeyName=send;SharedAccessKey=Zm9vYmFyYmF6"
	serviceBusEvidence   = "acceptance-resource-servicehook-azure-service-bus-topic-send"
)

// TestAccServicehookServiceBusTopicSend_basic creates a subscription with every
// option set to a non-default value, checks it on the service, changes every
// option, unsets them, imports it, and checks it is gone after destroy.
func TestAccServicehookServiceBusTopicSend_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	node := serviceBusType + ".test"

	before := fmt.Sprintf(`
resource %[1]q "test" {
  publisher_id              = "tfs"
  event_type                = "git.push"
  connection_string         = %[3]q
  topic_name                = "betterado-events"
  bypass_serializer         = true
  resource_details_to_send  = "minimal"
  messages_to_send          = "text"
  detailed_messages_to_send = "none"
  business_justification    = "feeds the build topic"
  resource_version          = "1.0-preview.1"
  publisher_inputs = {
    projectId = %[2]q
    branch    = "refs/heads/main"
  }
}
`, serviceBusType, projectID, serviceBusConnection)
	after := fmt.Sprintf(`
resource %[1]q "test" {
  publisher_id              = "tfs"
  event_type                = "git.push"
  connection_string         = %[3]q
  topic_name                = "betterado-events.v2"
  bypass_serializer         = false
  resource_details_to_send  = "none"
  messages_to_send          = "markdown"
  detailed_messages_to_send = "html"
  business_justification    = "feeds the second topic"
  resource_version          = "1.0"
  status                    = "disabledByUser"
  publisher_inputs = {
    projectId = %[2]q
    branch    = "refs/heads/release"
  }
}
`, serviceBusType, projectID, serviceBusConnection+"x")
	unset := fmt.Sprintf(`
resource %[1]q "test" {
  publisher_id      = "tfs"
  event_type        = "git.push"
  connection_string = %[3]q
  topic_name        = "betterado-events.v2"
  publisher_inputs = {
    projectId = %[2]q
  }
}
`, serviceBusType, projectID, serviceBusConnection+"x")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             hooksTypedDestroyed(serviceBusType),
		Steps: []resource.TestStep{
			{
				Config: before,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "publisher_id", "tfs"),
					resource.TestCheckResourceAttr(node, "event_type", "git.push"),
					resource.TestCheckResourceAttr(node, "connection_string", serviceBusConnection),
					resource.TestCheckResourceAttr(node, "topic_name", "betterado-events"),
					resource.TestCheckResourceAttr(node, "bypass_serializer", "true"),
					resource.TestCheckResourceAttr(node, "resource_details_to_send", "minimal"),
					resource.TestCheckResourceAttr(node, "messages_to_send", "text"),
					resource.TestCheckResourceAttr(node, "detailed_messages_to_send", "none"),
					resource.TestCheckResourceAttr(node, "business_justification", "feeds the build topic"),
					resource.TestCheckResourceAttr(node, "status", "enabled"),
					resource.TestCheckResourceAttr(node, "publisher_inputs.projectId", projectID),
					resource.TestCheckResourceAttr(node, "publisher_inputs.branch", "refs/heads/main"),
					resource.TestCheckResourceAttr(node, "publisher_inputs.%", "2"),
					resource.TestCheckResourceAttr(node, "resource_version", "1.0-preview.1"),
					resource.TestCheckResourceAttrSet(node, "event_description"),
					resource.TestCheckResourceAttrSet(node, "action_description"),
					hooksTypedOnService(node, serviceBusEvidence, "azureServiceBus", "serviceBusTopicSend", "git.push", map[string]string{
						"topicName": "betterado-events", "bypassSerializer": "true", "resourceDetailsToSend": "minimal",
						"messagesToSend": "text", "detailedMessagesToSend": "none", "businessJustification": "feeds the build topic",
					}, "connectionString", serviceBusConnection),
				),
			},
			{Config: before, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: after,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(node, "connection_string", serviceBusConnection+"x"),
					resource.TestCheckResourceAttr(node, "topic_name", "betterado-events.v2"),
					resource.TestCheckResourceAttr(node, "bypass_serializer", "false"),
					resource.TestCheckResourceAttr(node, "resource_details_to_send", "none"),
					resource.TestCheckResourceAttr(node, "messages_to_send", "markdown"),
					resource.TestCheckResourceAttr(node, "detailed_messages_to_send", "html"),
					resource.TestCheckResourceAttr(node, "business_justification", "feeds the second topic"),
					resource.TestCheckResourceAttr(node, "status", "disabledByUser"),
					resource.TestCheckResourceAttr(node, "resource_version", "1.0"),
					resource.TestCheckResourceAttr(node, "publisher_inputs.branch", "refs/heads/release"),
					hooksTypedOnService(node, serviceBusEvidence, "azureServiceBus", "serviceBusTopicSend", "git.push", map[string]string{
						"topicName": "betterado-events.v2", "bypassSerializer": "false", "resourceDetailsToSend": "none",
						"messagesToSend": "markdown", "detailedMessagesToSend": "html", "businessJustification": "feeds the second topic",
					}, "connectionString", serviceBusConnection+"x"),
				),
			},
			{Config: after, PlanOnly: true, ExpectNonEmptyPlan: false},
			hooksTypedImportStep(node, "connection_string"),
			{
				Config: unset,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(node, "bypass_serializer", "false"),
					resource.TestCheckNoResourceAttr(node, "resource_details_to_send"),
					resource.TestCheckNoResourceAttr(node, "messages_to_send"),
					resource.TestCheckNoResourceAttr(node, "detailed_messages_to_send"),
					resource.TestCheckNoResourceAttr(node, "business_justification"),
					hooksTypedAbsentOnService(node, "resourceDetailsToSend", "messagesToSend", "detailedMessagesToSend", "businessJustification"),
				),
			},
			{Config: unset, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccServicehookServiceBusTopicSend_publishers creates subscriptions for a
// publisher of the organisation host, one of the pipelines publisher in the
// shared project, and one of the release host (rm), and imports the last: the
// import has to find it on the release host.
func TestAccServicehookServiceBusTopicSend_publishers(t *testing.T) {
	projectID := SharedFixtureProjectID(t)

	config := fmt.Sprintf(`
resource %[1]q "pipelines" {
  publisher_id      = "pipelines"
  event_type        = "ms.vss-pipelines.run-state-changed-event"
  connection_string = %[3]q
  topic_name        = "pipeline-runs"
  publisher_inputs = {
    projectId = %[2]q
  }
}

resource %[1]q "release" {
  publisher_id      = "rm"
  event_type        = "ms.vss-release.release-created-event"
  connection_string = %[3]q
  topic_name        = "releases"
}
`, serviceBusType, projectID, serviceBusConnection)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             hooksTypedDestroyed(serviceBusType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(serviceBusType+".pipelines", "publisher_inputs.projectId", projectID),
					resource.TestCheckResourceAttr(serviceBusType+".release", "publisher_id", "rm"),
					resource.TestCheckNoResourceAttr(serviceBusType+".release", "publisher_inputs.%"),
					hooksTypedOnService(serviceBusType+".pipelines", serviceBusEvidence, "azureServiceBus", "serviceBusTopicSend",
						"ms.vss-pipelines.run-state-changed-event", map[string]string{"topicName": "pipeline-runs"}, "connectionString", serviceBusConnection),
					hooksTypedOnService(serviceBusType+".release", serviceBusEvidence, "azureServiceBus", "serviceBusTopicSend",
						"ms.vss-release.release-created-event", map[string]string{"topicName": "releases"}, "connectionString", serviceBusConnection),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			hooksTypedImportStep(serviceBusType+".release", "connection_string"),
			hooksTypedImportStep(serviceBusType+".pipelines", "connection_string"),
		},
	})
}

// TestAccServicehookServiceBusTopicSend_planValidation checks the attributes the
// service would reject are rejected at plan time.
func TestAccServicehookServiceBusTopicSend_planValidation(t *testing.T) {
	const base = `
resource "betterado_servicehook_azure_service_bus_service_bus_topic_send" "test" {
  publisher_id      = "tfs"
  event_type        = "git.push"
  connection_string = "Endpoint=sb://example.servicebus.windows.net/"
  topic_name        = %q
  %s
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      fmt.Sprintf(base, "-bad-name-", ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`topic_name may contain only letters`),
			},
			{
				Config:      fmt.Sprintf(base, "topic", `messages_to_send = "all"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)messages_to_send.*value must be one of`),
			},
		},
	})
}
