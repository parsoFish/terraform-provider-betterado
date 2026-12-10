//go:build (all || data_servicehook_publisher) && !exclude_data_servicehook_publisher

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// publisherOnTheService reads a publisher straight from the service through the
// host that serves it.
func publisherOnTheService(id string) (*servicehooks.Publisher, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("build client: %w", err)
	}
	hooks := clients.ServiceHooksClient
	if id == "rm" {
		hooks = clients.ServiceHooksReleaseClient
	}
	return hooks.GetPublisher(context.Background(), servicehooks.GetPublisherArgs{PublisherId: &id})
}

// checkPublisherAgainstTheService asserts that the data source holds the
// publisher's name and exactly the event types the service lists for it.
func checkPublisherAgainstTheService(node, id string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		want, err := publisherOnTheService(id)
		if err != nil {
			return fmt.Errorf("reading publisher %s from the service: %w", id, err)
		}
		if want.SupportedEvents == nil || len(*want.SupportedEvents) == 0 {
			return fmt.Errorf("the service lists no events for publisher %s", id)
		}
		got := map[string]bool{}
		for k, v := range res.Primary.Attributes {
			if strings.HasPrefix(k, "supported_events.") && strings.HasSuffix(k, ".id") && strings.Count(k, ".") == 2 {
				got[v] = true
			}
		}
		for _, e := range *want.SupportedEvents {
			if e.Id != nil && !got[*e.Id] {
				return fmt.Errorf("the service lists event %q for publisher %s, the data source does not (has %v)", *e.Id, id, got)
			}
		}
		if len(got) != len(*want.SupportedEvents) {
			return fmt.Errorf("the data source has %d events for publisher %s, the service %d", len(got), id, len(*want.SupportedEvents))
		}
		if want.Name != nil && res.Primary.Attributes["name"] != *want.Name {
			return fmt.Errorf("name is %q, the service has %q", res.Primary.Attributes["name"], *want.Name)
		}
		return nil
	}
}

// capturePublisherEvidence stores the service's own view of the publisher as live evidence.
func capturePublisherEvidence(id string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if p, err := publisherOnTheService(id); err == nil && p != nil {
			apiURL := fmt.Sprintf("%s/_apis/hooks/publishers/%s?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), id)
			_ = testutils.CaptureLiveEvidence("acceptance-data-servicehook-publisher", apiURL, p)
		}
		return nil
	}
}

// TestAccServicehookPublisherDataSource_basic reads one publisher served by the
// organisation host and one served by the release host and compares each with
// the service (servicehook-022).
func TestAccServicehookPublisherDataSource_basic(t *testing.T) {
	tfs := "data.betterado_servicehook_publisher.tfs"
	rm := "data.betterado_servicehook_publisher.rm"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{{
			Config: `
data "betterado_servicehook_publisher" "tfs" {
  id = "tfs"
}

data "betterado_servicehook_publisher" "rm" {
  id = "rm"
}
`,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(tfs, "id", "tfs"),
				resource.TestCheckResourceAttrSet(tfs, "name"),
				resource.TestCheckResourceAttrSet(tfs, "supported_events.0.id"),
				resource.TestCheckResourceAttrSet(tfs, "supported_events.0.name"),
				resource.TestCheckResourceAttrSet(tfs, "input_descriptors.0.id"),
				checkPublisherAgainstTheService(tfs, "tfs"),
				resource.TestCheckResourceAttr(rm, "id", "rm"),
				resource.TestCheckResourceAttrSet(rm, "supported_events.0.id"),
				checkPublisherAgainstTheService(rm, "rm"),
				capturePublisherEvidence("tfs"),
			),
		}},
	})
}

// TestAccServicehookPublisherDataSource_notFound checks that an unknown
// publisher id is an error, not an empty result.
func TestAccServicehookPublisherDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{{
			Config:      "data \"betterado_servicehook_publisher\" \"missing\" {\n  id = \"nonesuch\"\n}\n",
			ExpectError: regexp.MustCompile(`Publisher not found`),
		}},
	})
}
