//go:build (all || data_servicehook_consumer_actions) && !exclude_data_servicehook_consumer_actions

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

// TestAccServicehookConsumerActionsDataSource_serviceBus lists the three
// actions of the Azure Service Bus consumer and compares them with the service.
func TestAccServicehookConsumerActionsDataSource_serviceBus(t *testing.T) {
	const config = `
data "betterado_servicehook_consumer_actions" "service_bus" {
  consumer_id = "azureServiceBus"
}
`
	node := "data.betterado_servicehook_consumer_actions.service_bus"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkConsumerActionsMatchService(node, "azureServiceBus"),
					resource.TestCheckResourceAttr(node, "id", "azureServiceBus/actions"),
					resource.TestCheckResourceAttr(node, "actions.#", "3"),
					resource.TestCheckResourceAttr(node, "actions.0.consumer_id", "azureServiceBus"),
					resource.TestCheckResourceAttr(node, "actions.2.id", "serviceBusTopicSend"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccServicehookConsumerActionsDataSource_publisherFilter checks that the
// publisher filter is passed to the service.
func TestAccServicehookConsumerActionsDataSource_publisherFilter(t *testing.T) {
	const config = `
data "betterado_servicehook_consumer_actions" "bamboo" {
  consumer_id  = "bamboo"
  publisher_id = "tfs"
}
`
	node := "data.betterado_servicehook_consumer_actions.bamboo"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "publisher_id", "tfs"),
					resource.TestCheckResourceAttr(node, "actions.#", "1"),
					resource.TestCheckResourceAttr(node, "actions.0.id", "queueBuild"),
					resource.TestCheckResourceAttr(node, "actions.0.supported_event_types.#", "3"),
				),
			},
		},
	})
}

func TestAccServicehookConsumerActionsDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_servicehook_consumer_actions" "missing" {
  consumer_id = "no-such-consumer"
}
`,
				ExpectError: regexp.MustCompile(`Consumer not found`),
			},
		},
	})
}

func checkConsumerActionsMatchService(node, consumerID string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := hooksConsumerClients()
		if err != nil {
			return err
		}
		want, err := clients.ServiceHooksClient.ListConsumerActions(context.Background(), servicehooks.ListConsumerActionsArgs{ConsumerId: converter.String(consumerID)})
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-servicehook-consumer-actions", hooksConsumerAPIURL("/"+consumerID+"/actions"), want)

		checks := []resource.TestCheckFunc{resource.TestCheckResourceAttr(node, "actions.#", hooksConsumerItoa(len(*want)))}
		for i, a := range *want {
			p := "actions." + hooksConsumerItoa(i) + "."
			checks = append(
				checks,
				resource.TestCheckResourceAttr(node, p+"id", *a.Id),
				resource.TestCheckResourceAttr(node, p+"name", *a.Name),
				resource.TestCheckResourceAttr(node, p+"supported_event_types.#", hooksConsumerItoa(len(*a.SupportedEventTypes))),
				resource.TestCheckResourceAttr(node, p+"input_descriptors.#", hooksConsumerItoa(len(*a.InputDescriptors))),
			)
		}
		return resource.ComposeAggregateTestCheckFunc(checks...)(s)
	}
}
