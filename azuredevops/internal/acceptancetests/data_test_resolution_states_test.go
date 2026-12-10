//go:build (all || data_test_resolution_states) && !exclude_data_test_resolution_states

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccTestResolutionStatesData_basic reads the resolution states of the shared
// fixture project and compares every entry with what the service returns.
func TestAccTestResolutionStatesData_basic(t *testing.T) {
	tfNode := "data.betterado_test_resolution_states.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTestResolutionStatesData(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "resolution_states.#"),
					resource.TestCheckResourceAttrSet(tfNode, "resolution_states.0.id"),
					resource.TestCheckResourceAttrSet(tfNode, "resolution_states.0.name"),
					testResolutionStatesMatchLive(tfNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{Config: hclTestResolutionStatesData(), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// testResolutionStatesMatchLive lists the resolution states straight from the API and
// compares them, in order, with the data source.
func testResolutionStatesMatchLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("testResolutionStatesMatchLive: %s not in state", tfNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("testResolutionStatesMatchLive: building the client: %w", err)
		}
		live, err := clients.TestLookupsClient.GetResolutionStates(context.Background(), projectID)
		if err != nil {
			return fmt.Errorf("testResolutionStatesMatchLive: listing the resolution states: %w", err)
		}
		if len(live) == 0 {
			return fmt.Errorf("testResolutionStatesMatchLive: the service lists no resolution states for project %s", projectID)
		}
		url := fmt.Sprintf("%s/%s/_apis/TCMServiceMigration/testresolutionstate?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-resolution-states", url, live)

		if got := res.Primary.Attributes["resolution_states.#"]; got != strconv.Itoa(len(live)) {
			return fmt.Errorf("data source lists %s resolution states, the service %d", got, len(live))
		}
		for i, state := range live {
			prefix := fmt.Sprintf("resolution_states.%d.", i)
			if got, want := res.Primary.Attributes[prefix+"id"], strconv.Itoa(*state.Id); got != want {
				return fmt.Errorf("%sid is %s, the service says %s", prefix, got, want)
			}
			if got, want := res.Primary.Attributes[prefix+"name"], *state.Name; got != want {
				return fmt.Errorf("%sname is %q, the service says %q", prefix, got, want)
			}
		}
		return nil
	}
}

func hclTestResolutionStatesData() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_test_resolution_states" "test" {
  project_id = data.betterado_project.project.id
}
`, SharedFixtureProjectName)
}
