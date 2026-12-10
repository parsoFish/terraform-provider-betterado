//go:build (all || data_servicehook_publishers) && !exclude_data_servicehook_publishers

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// publisherIDsOnTheService returns the ids of the publishers the organisation
// host and the release host list, straight from the service.
func publisherIDsOnTheService() (map[string]bool, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("build client: %w", err)
	}
	ids := map[string]bool{}
	for _, hooks := range []servicehooks.Client{clients.ServiceHooksClient, clients.ServiceHooksReleaseClient} {
		listed, err := hooks.ListPublishers(context.Background(), servicehooks.ListPublishersArgs{})
		if err != nil {
			return nil, err
		}
		for _, p := range *listed {
			if p.Id != nil {
				ids[*p.Id] = true
			}
		}
	}
	return ids, nil
}

// checkPublishersAgainstTheService asserts that the data source lists exactly
// the publishers the service lists and that every publisher has its id and name.
func checkPublishersAgainstTheService(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		want, err := publisherIDsOnTheService()
		if err != nil {
			return fmt.Errorf("listing publishers from the service: %w", err)
		}
		got := map[string]bool{}
		for k, v := range res.Primary.Attributes {
			if strings.HasPrefix(k, "publishers.") && strings.HasSuffix(k, ".id") && strings.Count(k, ".") == 2 {
				got[v] = true
			}
		}
		for id := range want {
			if !got[id] {
				return fmt.Errorf("the service lists publisher %q, the data source does not (has %v)", id, got)
			}
		}
		for id := range got {
			if !want[id] {
				return fmt.Errorf("the data source lists publisher %q, the service does not", id)
			}
		}
		return nil
	}
}

// TestAccServicehookPublishersDataSource_basic reads every publisher with its
// events and input descriptors and compares the list with the service's own
// (servicehook-021).
func TestAccServicehookPublishersDataSource_basic(t *testing.T) {
	node := "data.betterado_servicehook_publishers.all"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{{
			Config: `data "betterado_servicehook_publishers" "all" {}`,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttrSet(node, "id"),
				checkPublishersAgainstTheService(node),
				resource.TestCheckResourceAttrSet(node, "publishers.0.id"),
				resource.TestCheckResourceAttrSet(node, "publishers.0.name"),
				captureServicehookPublishersEvidence(),
			),
		}},
	})
}

// TestAccServicehookPublishersDataSource_query covers the filters
// (servicehook-152): publisher_ids narrows the list to the named publishers and
// publisher_inputs is passed to the service's publishers query.
func TestAccServicehookPublishersDataSource_query(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	byID := "data.betterado_servicehook_publishers.by_id"
	byInputs := "data.betterado_servicehook_publishers.by_inputs"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
data "betterado_servicehook_publishers" "by_id" {
  publisher_ids = ["tfs", "rm"]
}

data "betterado_servicehook_publishers" "by_inputs" {
  publisher_ids = ["tfs"]
  publisher_inputs = {
    projectId = %[1]q
  }
}
`, projectID),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(byID, "publishers.#", "2"),
				resource.TestCheckResourceAttr(byID, "publishers.0.id", "rm"),
				resource.TestCheckResourceAttr(byID, "publishers.1.id", "tfs"),
				resource.TestCheckResourceAttrSet(byID, "publishers.1.supported_events.0.id"),
				resource.TestCheckResourceAttr(byInputs, "publishers.#", "1"),
				resource.TestCheckResourceAttr(byInputs, "publishers.0.id", "tfs"),
				resource.TestCheckResourceAttrSet(byInputs, "publishers.0.input_descriptors.0.id"),
			),
		}},
	})
}

// captureServicehookPublishersEvidence stores the service's publisher list as live evidence.
func captureServicehookPublishersEvidence() resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return nil //nolint:nilerr // evidence is best effort
		}
		listed, err := clients.ServiceHooksClient.ListPublishers(context.Background(), servicehooks.ListPublishersArgs{})
		if err == nil && listed != nil {
			apiURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") + "/_apis/hooks/publishers?api-version=7.1"
			_ = testutils.CaptureLiveEvidence("acceptance-data-servicehook-publishers", apiURL, listed)
		}
		return nil
	}
}
