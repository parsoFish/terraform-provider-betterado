//go:build (all || data_test_failure_types) && !exclude_data_test_failure_types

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

// TestAccTestFailureTypesData_basic reads the failure types of the shared fixture
// project and compares every entry with what the service returns.
func TestAccTestFailureTypesData_basic(t *testing.T) {
	tfNode := "data.betterado_test_failure_types.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTestFailureTypesData(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "failure_types.#"),
					// Every project carries the built-in types, "None" first.
					resource.TestCheckResourceAttr(tfNode, "failure_types.0.id", "0"),
					resource.TestCheckResourceAttr(tfNode, "failure_types.0.name", "None"),
					testFailureTypesMatchLive(tfNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{Config: hclTestFailureTypesData(), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// testFailureTypesMatchLive lists the failure types straight from the API and compares
// them, in order, with the data source.
func testFailureTypesMatchLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("testFailureTypesMatchLive: %s not in state", tfNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("testFailureTypesMatchLive: building the client: %w", err)
		}
		live, err := clients.TestLookupsClient.GetFailureTypes(context.Background(), projectID)
		if err != nil {
			return fmt.Errorf("testFailureTypesMatchLive: listing the failure types: %w", err)
		}
		url := fmt.Sprintf("%s/%s/_apis/TCMServiceMigration/testfailuretype?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-failure-types", url, live)

		if got := res.Primary.Attributes["failure_types.#"]; got != strconv.Itoa(len(live)) {
			return fmt.Errorf("data source lists %s failure types, the service %d", got, len(live))
		}
		for i, ft := range live {
			prefix := fmt.Sprintf("failure_types.%d.", i)
			if got, want := res.Primary.Attributes[prefix+"id"], strconv.Itoa(*ft.Id); got != want {
				return fmt.Errorf("%sid is %s, the service says %s", prefix, got, want)
			}
			if got, want := res.Primary.Attributes[prefix+"name"], *ft.Name; got != want {
				return fmt.Errorf("%sname is %q, the service says %q", prefix, got, want)
			}
		}
		return nil
	}
}

func hclTestFailureTypesData() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_test_failure_types" "test" {
  project_id = data.betterado_project.project.id
}
`, SharedFixtureProjectName)
}
