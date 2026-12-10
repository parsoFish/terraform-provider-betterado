//go:build (all || data_test_suites) && !exclude_data_test_suites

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// testSuitesAccLicenceEnv is the opt-in of the tests that need a test plan: see
// testSuiteEntryOrderAccLicenceEnv.
const testSuitesAccLicenceEnv = "AZDO_TEST_TESTPLAN_LICENCE"

// TestAccDataTestSuites_basic lists the suites of a new test plan: the root suite and two
// children, each child pointing at the root.
func TestAccDataTestSuites_basic(t *testing.T) {
	testSuitesAccRequireLicence(t)
	name := testutils.GenerateResourceName()
	node := "data.betterado_test_suites.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testSuitesAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestSuitesData(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "suites.#", "3"),
					testSuitesAccCheckSuite(node, name+"-root-child", "staticTestSuite", "betterado_test_plan.test", "root_suite_id"),
					testSuitesAccCheckSuite(node, name+"-other-child", "staticTestSuite", "betterado_test_plan.test", "root_suite_id"),
				),
			},
			{Config: hclTestSuitesData(name), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func testSuitesAccRequireLicence(t *testing.T) {
	t.Helper()
	if v := os.Getenv(testSuitesAccLicenceEnv); v != "1" {
		t.Skip("a test plan needs the Basic + Test Plans access level; " + testSuitesAccLicenceEnv + "=1 not set")
	}
}

func hclTestSuitesData(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_test_plan" "test" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
}

resource "betterado_test_suite" "child" {
  project_id      = data.betterado_project.project.id
  plan_id         = betterado_test_plan.test.id
  parent_suite_id = betterado_test_plan.test.root_suite_id
  name            = "%[2]s-root-child"
  suite_type      = "staticTestSuite"
}

resource "betterado_test_suite" "other" {
  project_id      = data.betterado_project.project.id
  plan_id         = betterado_test_plan.test.id
  parent_suite_id = betterado_test_plan.test.root_suite_id
  name            = "%[2]s-other-child"
  suite_type      = "staticTestSuite"
}

data "betterado_test_suites" "test" {
  project_id = data.betterado_project.project.id
  plan_id    = betterado_test_plan.test.id
  depends_on = [betterado_test_suite.child, betterado_test_suite.other]
}
`, SharedFixtureProjectName, name)
}

// testSuitesAccCheckSuite finds the suite called name in the list and checks its type and
// that its parent is the id held by the attribute of the resource in the state.
func testSuitesAccCheckSuite(node, name, suiteType, parentResource, parentAttr string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := rs.Primary.Attributes
		count, err := strconv.Atoi(attrs["suites.#"])
		if err != nil {
			return fmt.Errorf("suites.#: %w", err)
		}
		parent := s.RootModule().Resources[parentResource].Primary.Attributes[parentAttr]
		for i := 0; i < count; i++ {
			prefix := fmt.Sprintf("suites.%d.", i)
			if attrs[prefix+"name"] != name {
				continue
			}
			if attrs[prefix+"suite_type"] != suiteType {
				return fmt.Errorf("suite %q has type %q, want %q", name, attrs[prefix+"suite_type"], suiteType)
			}
			if attrs[prefix+"parent_suite_id"] != parent {
				return fmt.Errorf("suite %q has parent %q, want %q", name, attrs[prefix+"parent_suite_id"], parent)
			}
			return nil
		}
		return fmt.Errorf("suite %q is not in the list", name)
	}
}

func testSuitesAccCheckDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_test_plan" {
			continue
		}
		planID, err := strconv.Atoi(rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("test plan id %q: %w", rs.Primary.ID, err)
		}
		projectID := rs.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			plan, err := clients.TestPlanClient.GetTestPlanById(context.Background(), testplan.GetTestPlanByIdArgs{Project: &projectID, PlanId: &planID})
			if err != nil {
				if strings.Contains(err.Error(), "404") || strings.Contains(strings.ToLower(err.Error()), "not found") {
					return nil
				}
				return fmt.Errorf("reading test plan %d after destroy: %w", planID, err)
			}
			if plan != nil {
				return fmt.Errorf("test plan %d still exists after destroy", planID)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}
