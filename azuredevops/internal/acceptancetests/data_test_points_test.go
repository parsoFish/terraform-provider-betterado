//go:build (all || data_test_points) && !exclude_data_test_points

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// testPointsLicenceEnvVar opts in to the tests that need a test plan: the service
// refuses plan creation ("You are not authorized to access this API") unless the PAT
// owner holds the Basic + Test Plans access level, a paid licence these tests never buy.
const testPointsLicenceEnvVar = "AZDO_TEST_TESTPLAN_LICENCE"

// testPointsSettleDelay gives a dynamic suite time to populate its points before the
// data source reads them.
const testPointsSettleDelay = 30 * time.Second

// TestAccTestPointsData_basic lists the points of a dynamic suite whose query selects
// the test case the test creates, and compares them with the service. It needs the
// Basic + Test Plans access level (AZDO_TEST_TESTPLAN_LICENCE=1).
func TestAccTestPointsData_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "data.betterado_test_points.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			if os.Getenv(testPointsLicenceEnvVar) == "" {
				t.Skipf("creating a test plan needs the Basic + Test Plans access level; %s not set", testPointsLicenceEnvVar)
			}
			testutils.PreCheck(t, nil)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testPointsCheckPlansGone,
		Steps: []resource.TestStep{
			{Config: hclTestPointsFixture(name)},
			{
				PreConfig: func() { time.Sleep(testPointsSettleDelay) },
				Config:    hclTestPointsFixture(name) + hclTestPointsData(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "points.0.id"),
					resource.TestCheckResourceAttr(tfNode, "points.0.test_case_name", name+"-case"),
					resource.TestCheckResourceAttrPair(tfNode, "points.0.suite_id", "betterado_test_suite.test", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "points.0.plan_id", "betterado_test_plan.test", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "points.0.configuration_id"),
					testPointsMatchLive(tfNode),
				),
			},
			{Config: hclTestPointsFixture(name) + hclTestPointsData(), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// testPointsMatchLive lists the suite's points straight from the API and compares the
// ids, in order, with the data source.
func testPointsMatchLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("testPointsMatchLive: %s not in state", tfNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		planID, err := strconv.Atoi(res.Primary.Attributes["plan_id"])
		if err != nil {
			return fmt.Errorf("testPointsMatchLive: plan_id: %w", err)
		}
		suiteID, err := strconv.Atoi(res.Primary.Attributes["suite_id"])
		if err != nil {
			return fmt.Errorf("testPointsMatchLive: suite_id: %w", err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("testPointsMatchLive: building the client: %w", err)
		}
		identityRef := true
		live, err := clients.TestPlanClient.GetPointsList(context.Background(), testplan.GetPointsListArgs{
			Project: &projectID, PlanId: &planID, SuiteId: &suiteID, ReturnIdentityRef: &identityRef,
		})
		if err != nil {
			return fmt.Errorf("testPointsMatchLive: listing the points: %w", err)
		}
		url := fmt.Sprintf("%s/%s/_apis/testplan/Plans/%d/Suites/%d/TestPoint?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, planID, suiteID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-points", url, live)

		if len(live.Value) == 0 {
			return fmt.Errorf("the suite has no test points on the service")
		}
		if got := res.Primary.Attributes["points.#"]; got != strconv.Itoa(len(live.Value)) {
			return fmt.Errorf("data source lists %s points, the service %d", got, len(live.Value))
		}
		for i, point := range live.Value {
			if got := res.Primary.Attributes[fmt.Sprintf("points.%d.id", i)]; got != strconv.Itoa(*point.Id) {
				return fmt.Errorf("points.%d.id is %s, the service says %d", i, got, *point.Id)
			}
		}
		return nil
	}
}

// testPointsCheckPlansGone asserts every test plan of the state is gone from the service.
func testPointsCheckPlansGone(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("testPointsCheckPlansGone: building the client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_test_plan" {
			continue
		}
		planID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("test plan ID %q cannot be parsed: %w", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			plan, err := clients.TestPlanClient.GetTestPlanById(context.Background(), testplan.GetTestPlanByIdArgs{Project: &projectID, PlanId: &planID})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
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

// hclTestPointsFixture is a plan with a dynamic suite whose query selects one test case
// the configuration also creates: the service lists that case, under the default
// configuration, as the suite's test point.
func hclTestPointsFixture(name string) string {
	query := fmt.Sprintf("SELECT [System.Id] FROM WorkItems WHERE [System.TeamProject] = @project AND [System.WorkItemType] = 'Test Case' AND [System.Title] = '%s-case'", name)
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_test_plan" "test" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
}

resource "betterado_workitem" "case" {
  project_id = data.betterado_project.project.id
  type       = "Test Case"
  title      = "%[2]s-case"
}

resource "betterado_test_suite" "test" {
  project_id      = data.betterado_project.project.id
  plan_id         = betterado_test_plan.test.id
  parent_suite_id = betterado_test_plan.test.root_suite_id
  name            = "%[2]s-dynamic"
  suite_type      = "dynamicTestSuite"
  query_string    = %[3]q
  depends_on      = [betterado_workitem.case]
}
`, SharedFixtureProjectName, name, query)
}

func hclTestPointsData() string {
	return `
data "betterado_test_points" "test" {
  project_id = data.betterado_project.project.id
  plan_id    = betterado_test_plan.test.id
  suite_id   = betterado_test_suite.test.id
}
`
}
