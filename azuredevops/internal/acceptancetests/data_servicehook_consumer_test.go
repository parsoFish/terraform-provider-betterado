//go:build (all || data_servicehook_consumer) && !exclude_data_servicehook_consumer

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

// TestAccServicehookConsumerDataSource_bamboo reads an `external` consumer that
// takes credentials, and one that takes none, and asserts the detail against
// what the service returns.
func TestAccServicehookConsumerDataSource_bamboo(t *testing.T) {
	const config = `
data "betterado_servicehook_consumer" "bamboo" {
  consumer_id = "bamboo"
}

data "betterado_servicehook_consumer" "web_hooks" {
  consumer_id = "webHooks"
}
`
	bamboo := "data.betterado_servicehook_consumer.bamboo"
	webHooks := "data.betterado_servicehook_consumer.web_hooks"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkConsumerMatchesService(bamboo, "bamboo"),
					resource.TestCheckResourceAttr(bamboo, "id", "bamboo"),
					resource.TestCheckResourceAttr(bamboo, "consumer_id", "bamboo"),
					resource.TestCheckResourceAttr(bamboo, "authentication_type", "external"),
					resource.TestCheckResourceAttrSet(bamboo, "name"),
					resource.TestCheckResourceAttr(bamboo, "input_descriptors.#", "3"),
					resource.TestCheckResourceAttr(bamboo, "input_descriptors.0.id", "serverBaseUrl"),
					resource.TestCheckResourceAttr(bamboo, "input_descriptors.2.id", "password"),
					resource.TestCheckResourceAttr(bamboo, "input_descriptors.2.is_confidential", "true"),
					resource.TestCheckResourceAttr(bamboo, "actions.#", "1"),
					resource.TestCheckResourceAttr(bamboo, "actions.0.id", "queueBuild"),
					resource.TestCheckResourceAttr(bamboo, "actions.0.consumer_id", "bamboo"),
					resource.TestCheckResourceAttr(bamboo, "actions.0.supported_event_types.#", "3"),
					resource.TestCheckResourceAttr(bamboo, "actions.0.input_descriptors.0.id", "planName"),
					resource.TestCheckResourceAttr(bamboo, "actions.0.input_descriptors.0.validation.is_required", "true"),
					resource.TestCheckResourceAttr(webHooks, "id", "webHooks"),
					resource.TestCheckResourceAttr(webHooks, "authentication_type", "none"),
					resource.TestCheckResourceAttr(webHooks, "input_descriptors.#", "0"),
					resource.TestCheckResourceAttr(webHooks, "actions.0.id", "httpRequest"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func TestAccServicehookConsumerDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_servicehook_consumer" "missing" {
  consumer_id = "no-such-consumer"
}
`,
				ExpectError: regexp.MustCompile(`Consumer not found`),
			},
		},
	})
}

// checkConsumerMatchesService compares the data source with a direct call to
// the service: name, description, authentication type, and the ids of the
// inputs and of the actions with their supported event types.
func checkConsumerMatchesService(node, consumerID string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := hooksConsumerClients()
		if err != nil {
			return err
		}
		want, err := clients.ServiceHooksClient.GetConsumer(context.Background(), servicehooks.GetConsumerArgs{ConsumerId: converter.String(consumerID)})
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-servicehook-consumer", hooksConsumerAPIURL("/"+consumerID), want)

		checks := []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "name", *want.Name),
			resource.TestCheckResourceAttr(node, "description", *want.Description),
			resource.TestCheckResourceAttr(node, "authentication_type", string(*want.AuthenticationType)),
		}
		for i, in := range *want.InputDescriptors {
			checks = append(checks, resource.TestCheckResourceAttr(node, "input_descriptors."+hooksConsumerItoa(i)+".id", *in.Id))
		}
		for i, a := range *want.Actions {
			p := "actions." + hooksConsumerItoa(i) + "."
			checks = append(
				checks,
				resource.TestCheckResourceAttr(node, p+"id", *a.Id),
				resource.TestCheckResourceAttr(node, p+"supported_event_types.#", hooksConsumerItoa(len(*a.SupportedEventTypes))),
				resource.TestCheckResourceAttr(node, p+"input_descriptors.#", hooksConsumerItoa(len(*a.InputDescriptors))),
			)
		}
		return resource.ComposeAggregateTestCheckFunc(checks...)(s)
	}
}
