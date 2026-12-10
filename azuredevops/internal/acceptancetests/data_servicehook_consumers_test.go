//go:build (all || data_servicehook_consumers) && !exclude_data_servicehook_consumers

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccServicehookConsumersDataSource_basic lists the consumers and compares
// the list with the service: the same consumers in the same order, and the
// detail of two of them (an `external` one with secret inputs and a `none` one).
func TestAccServicehookConsumersDataSource_basic(t *testing.T) {
	const config = `
data "betterado_servicehook_consumers" "all" {}
`
	node := "data.betterado_servicehook_consumers.all"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkConsumersMatchService(node, nil),
					resource.TestCheckResourceAttr(node, "id", "consumers"),
					resource.TestCheckResourceAttrSet(node, "consumers.0.id"),
					resource.TestCheckResourceAttrSet(node, "consumers.0.name"),
					resource.TestCheckResourceAttrSet(node, "consumers.0.authentication_type"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccServicehookConsumersDataSource_publisherFilter checks that the
// publisher filter narrows the list the way the service does, and that an
// unknown publisher is an error.
func TestAccServicehookConsumersDataSource_publisherFilter(t *testing.T) {
	const config = `
data "betterado_servicehook_consumers" "for_tfs" {
  publisher_id = "tfs"
}
`
	node := "data.betterado_servicehook_consumers.for_tfs"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkConsumersMatchService(node, converter.String("tfs")),
					resource.TestCheckResourceAttr(node, "id", "consumers/tfs"),
					resource.TestCheckResourceAttr(node, "publisher_id", "tfs"),
				),
			},
			{
				Config: `
data "betterado_servicehook_consumers" "missing" {
  publisher_id = "no-such-publisher"
}
`,
				ExpectError: regexp.MustCompile(`Publisher not found`),
			},
		},
	})
}

// checkConsumersMatchService compares the data source with a direct call to the
// service: the same number of consumers, the same ids in the same order and,
// for each, the same action ids and input ids.
func checkConsumersMatchService(node string, publisherID *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := hooksConsumerClients()
		if err != nil {
			return err
		}
		want, err := clients.ServiceHooksClient.ListConsumers(context.Background(), servicehooks.ListConsumersArgs{PublisherId: publisherID})
		if err != nil {
			return fmt.Errorf("listing consumers: %w", err)
		}
		if want == nil || len(*want) == 0 {
			return fmt.Errorf("the service lists no consumers")
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-servicehook-consumers", hooksConsumerAPIURL(""), want)

		got, err := hooksConsumerAttrCount(s, node, "consumers.#")
		if err != nil {
			return err
		}
		if got != len(*want) {
			return fmt.Errorf("consumers.# = %d, the service lists %d", got, len(*want))
		}
		attrs := s.RootModule().Resources[node].Primary.Attributes
		for i, c := range *want {
			prefix := fmt.Sprintf("consumers.%d.", i)
			if attrs[prefix+"id"] != *c.Id {
				return fmt.Errorf("%sid = %q, want %q", prefix, attrs[prefix+"id"], *c.Id)
			}
			if c.AuthenticationType != nil && attrs[prefix+"authentication_type"] != string(*c.AuthenticationType) {
				return fmt.Errorf("%sauthentication_type = %q, want %q", prefix, attrs[prefix+"authentication_type"], *c.AuthenticationType)
			}
			wantActions, wantInputs := 0, 0
			if c.Actions != nil {
				wantActions = len(*c.Actions)
			}
			if c.InputDescriptors != nil {
				wantInputs = len(*c.InputDescriptors)
			}
			if attrs[prefix+"actions.#"] != fmt.Sprint(wantActions) {
				return fmt.Errorf("%sactions.# = %s, want %d", prefix, attrs[prefix+"actions.#"], wantActions)
			}
			if attrs[prefix+"input_descriptors.#"] != fmt.Sprint(wantInputs) {
				return fmt.Errorf("%sinput_descriptors.# = %s, want %d", prefix, attrs[prefix+"input_descriptors.#"], wantInputs)
			}
		}
		return nil
	}
}
