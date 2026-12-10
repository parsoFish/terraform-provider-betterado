//go:build (all || data_servicehook_consumer_action) && !exclude_data_servicehook_consumer_action

package acceptancetests

import (
	"context"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccServicehookConsumerActionDataSource_basic reads two actions: one that
// supports every event type and has enumerated inputs, and one that supports
// three named event types.
func TestAccServicehookConsumerActionDataSource_basic(t *testing.T) {
	const config = `
data "betterado_servicehook_consumer_action" "topic_send" {
  consumer_id        = "azureServiceBus"
  consumer_action_id = "serviceBusTopicSend"
}

data "betterado_servicehook_consumer_action" "queue_build" {
  consumer_id        = "bamboo"
  consumer_action_id = "queueBuild"
}
`
	topic := "data.betterado_servicehook_consumer_action.topic_send"
	build := "data.betterado_servicehook_consumer_action.queue_build"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkConsumerActionMatchesService(topic, "azureServiceBus", "serviceBusTopicSend"),
					checkConsumerActionMatchesService(build, "bamboo", "queueBuild"),
					resource.TestCheckResourceAttr(topic, "id", "azureServiceBus/serviceBusTopicSend"),
					resource.TestCheckResourceAttr(topic, "supported_event_types.#", "1"),
					resource.TestCheckResourceAttr(topic, "supported_event_types.0", "*"),
					resource.TestCheckResourceAttr(topic, "allow_resource_version_override", "true"),
					resource.TestCheckResourceAttr(topic, "input_descriptors.0.id", "topicName"),
					resource.TestCheckResourceAttr(topic, "input_descriptors.0.validation.is_required", "true"),
					resource.TestCheckResourceAttr(topic, "input_descriptors.0.validation.max_length", "50"),
					resource.TestCheckResourceAttr(topic, "input_descriptors.0.has_dynamic_value_information", "true"),
					resource.TestCheckResourceAttr(topic, "input_descriptors.0.dependency_input_ids.0", "connectionString"),
					resource.TestCheckResourceAttr(topic, "input_descriptors.3.id", "messagesToSend"),
					resource.TestCheckResourceAttr(topic, "input_descriptors.3.values.is_limited_to_possible_values", "true"),
					resource.TestCheckResourceAttr(topic, "input_descriptors.3.values.possible_values.#", "5"),
					resource.TestCheckResourceAttr(build, "supported_event_types.#", "3"),
					resource.TestCheckResourceAttr(build, "supported_event_types.0", "git.push"),
					resource.TestCheckResourceAttr(build, "input_descriptors.0.id", "planName"),
					resource.TestCheckResourceAttr(build, "input_descriptors.1.id", "businessJustification"),
					resource.TestCheckResourceAttr(build, "input_descriptors.1.validation.max_length", "1024"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func TestAccServicehookConsumerActionDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_servicehook_consumer_action" "missing" {
  consumer_id        = "bamboo"
  consumer_action_id = "no-such-action"
}
`,
				ExpectError: regexp.MustCompile(`Consumer action not found`),
			},
		},
	})
}

func checkConsumerActionMatchesService(node, consumerID, actionID string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := hooksConsumerClients()
		if err != nil {
			return err
		}
		want, err := clients.ServiceHooksClient.GetConsumerAction(context.Background(), servicehooks.GetConsumerActionArgs{
			ConsumerId: converter.String(consumerID), ConsumerActionId: converter.String(actionID),
		})
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-servicehook-consumer-action", hooksConsumerAPIURL("/"+consumerID+"/actions/"+actionID), want)

		checks := []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "name", *want.Name),
			resource.TestCheckResourceAttr(node, "description", *want.Description),
			resource.TestCheckResourceAttr(node, "supported_event_types.#", hooksConsumerItoa(len(*want.SupportedEventTypes))),
			resource.TestCheckResourceAttr(node, "input_descriptors.#", hooksConsumerItoa(len(*want.InputDescriptors))),
		}
		for i, in := range *want.InputDescriptors {
			checks = append(checks, resource.TestCheckResourceAttr(node, "input_descriptors."+hooksConsumerItoa(i)+".id", *in.Id))
		}
		return resource.ComposeAggregateTestCheckFunc(checks...)(s)
	}
}
