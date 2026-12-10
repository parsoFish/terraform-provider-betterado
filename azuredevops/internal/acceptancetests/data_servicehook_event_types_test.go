//go:build (all || data_servicehook_event_types || data_servicehook_event_type) && !exclude_data_servicehook_event_types && !exclude_data_servicehook_event_type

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

// eventTypesOnTheService lists the event types of a publisher straight from
// the service, through the host that serves the publisher.
func eventTypesOnTheService(publisher string) ([]servicehooks.EventTypeDescriptor, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("build client: %w", err)
	}
	hooks := clients.ServiceHooksClient
	if publisher == "rm" {
		hooks = clients.ServiceHooksReleaseClient
	}
	listed, err := hooks.ListEventTypes(context.Background(), servicehooks.ListEventTypesArgs{PublisherId: &publisher})
	if err != nil {
		return nil, err
	}
	if listed == nil {
		return nil, nil
	}
	return *listed, nil
}

// checkEventTypesAgainstTheService asserts that the data source lists exactly
// the event types the service lists for the publisher.
func checkEventTypesAgainstTheService(node, publisher string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		listed, err := eventTypesOnTheService(publisher)
		if err != nil {
			return fmt.Errorf("listing the event types of %s from the service: %w", publisher, err)
		}
		if len(listed) == 0 {
			return fmt.Errorf("the service lists no event types for %s", publisher)
		}
		got := map[string]bool{}
		for k, v := range res.Primary.Attributes {
			if strings.HasPrefix(k, "event_types.") && strings.HasSuffix(k, ".id") && strings.Count(k, ".") == 2 {
				got[v] = true
			}
		}
		if len(got) != len(listed) {
			return fmt.Errorf("the data source lists %d event types, the service %d", len(got), len(listed))
		}
		for _, e := range listed {
			if e.Id == nil || !got[*e.Id] {
				return fmt.Errorf("the service lists event type %v, the data source does not (has %v)", e.Id, got)
			}
		}
		if got := res.Primary.Attributes["publisher_id"]; got != publisher {
			return fmt.Errorf("publisher_id is %q, want %q", got, publisher)
		}
		return nil
	}
}

// TestAccServicehookEventTypesDataSource_basic lists the event types of an
// organisation-host publisher and of the release-host publisher and compares
// both with the service's own listing (servicehook-023).
func TestAccServicehookEventTypesDataSource_basic(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{{
			Config: `
data "betterado_servicehook_event_types" "tfs" {
  publisher_id = "tfs"
}

data "betterado_servicehook_event_types" "rm" {
  publisher_id = "rm"
}
`,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("data.betterado_servicehook_event_types.tfs", "id", "tfs"),
				checkEventTypesAgainstTheService("data.betterado_servicehook_event_types.tfs", "tfs"),
				resource.TestCheckResourceAttrSet("data.betterado_servicehook_event_types.tfs", "event_types.0.name"),
				resource.TestCheckResourceAttrSet("data.betterado_servicehook_event_types.tfs", "event_types.0.supported_resource_versions.#"),
				checkEventTypesAgainstTheService("data.betterado_servicehook_event_types.rm", "rm"),
				captureEventTypesEvidence("tfs"),
			),
		}},
	})
}

// captureEventTypesEvidence stores the service's own listing as live evidence.
// Best effort: a capture failure never fails the test.
func captureEventTypesEvidence(publisher string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		listed, err := eventTypesOnTheService(publisher)
		if err == nil {
			orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
			apiURL := fmt.Sprintf("%s/_apis/hooks/publishers/%s/eventTypes?api-version=7.1", orgURL, publisher)
			_ = testutils.CaptureLiveEvidence("acceptance-data-servicehook-event-types", apiURL, listed)
		}
		return nil
	}
}

// TestAccServicehookEventTypeDataSource_basic reads one event type of an
// organisation-host publisher and of the release-host publisher and checks it
// against the service (servicehook-024).
func TestAccServicehookEventTypeDataSource_basic(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_servicehook_event_type" "push" {
  publisher_id  = "tfs"
  event_type_id = "git.push"
}

data "betterado_servicehook_event_type" "release" {
  publisher_id  = "rm"
  event_type_id = "ms.vss-release.release-created-event"
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.betterado_servicehook_event_type.push", "id", "tfs/git.push"),
					resource.TestCheckResourceAttrSet("data.betterado_servicehook_event_type.push", "name"),
					resource.TestCheckResourceAttrSet("data.betterado_servicehook_event_type.push", "description"),
					resource.TestCheckResourceAttrSet("data.betterado_servicehook_event_type.push", "supported_resource_versions.#"),
					resource.TestCheckResourceAttrSet("data.betterado_servicehook_event_type.push", "input_descriptors.#"),
					resource.TestCheckResourceAttr("data.betterado_servicehook_event_type.release", "id", "rm/ms.vss-release.release-created-event"),
					resource.TestCheckResourceAttrSet("data.betterado_servicehook_event_type.release", "name"),
					checkEventTypeAgainstTheService("data.betterado_servicehook_event_type.push", "tfs", "git.push"),
					checkEventTypeAgainstTheService("data.betterado_servicehook_event_type.release", "rm", "ms.vss-release.release-created-event"),
				),
			},
			{
				Config: `
data "betterado_servicehook_event_type" "missing" {
  publisher_id  = "tfs"
  event_type_id = "not.an.event"
}
`,
				ExpectError: regexp.MustCompile(`(?s)not.an.event`),
			},
		},
	})
}

// checkEventTypeAgainstTheService compares the data source's name and the
// number of its inputs with what the service returns for the event type.
func checkEventTypeAgainstTheService(node, publisher, eventType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		listed, err := eventTypesOnTheService(publisher)
		if err != nil {
			return fmt.Errorf("listing the event types of %s from the service: %w", publisher, err)
		}
		for _, e := range listed {
			if e.Id == nil || *e.Id != eventType {
				continue
			}
			if e.Name == nil || res.Primary.Attributes["name"] != *e.Name {
				return fmt.Errorf("name is %q, the service has %v", res.Primary.Attributes["name"], e.Name)
			}
			want := 0
			if e.InputDescriptors != nil {
				want = len(*e.InputDescriptors)
			}
			if got := res.Primary.Attributes["input_descriptors.#"]; got != fmt.Sprint(want) {
				return fmt.Errorf("the data source has %s input descriptors, the service %d", got, want)
			}
			return nil
		}
		return fmt.Errorf("the service lists no event type %s for %s", eventType, publisher)
	}
}
