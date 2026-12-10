//go:build (all || resource_test_point_tester) && !exclude_resource_test_point_tester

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

// testPointTesterLicenceEnvVar opts in to the tests that need a test plan: the service
// refuses plan creation ("You are not authorized to access this API") unless the PAT
// owner holds the Basic + Test Plans access level, a paid licence these tests never buy.
const testPointTesterLicenceEnvVar = "AZDO_TEST_TESTPLAN_LICENCE"

// testPointTesterSettleDelay gives a dynamic suite time to populate its points.
const testPointTesterSettleDelay = 30 * time.Second

// TestAccTestPointTester_basic assigns the organisation owner as the tester of a test
// point of a dynamic suite, reads it back, and imports it. It needs the Basic + Test
// Plans access level (AZDO_TEST_TESTPLAN_LICENCE=1). The test plan lives only as long as
// the test, so destroying it also removes the point: the tester assignment is restored
// by the resource first (to the tester the point had, none being unassignable).
func TestAccTestPointTester_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_test_point_tester.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			if os.Getenv(testPointTesterLicenceEnvVar) == "" {
				t.Skipf("creating a test plan needs the Basic + Test Plans access level; %s not set", testPointTesterLicenceEnvVar)
			}
			testutils.PreCheck(t, nil)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testPointTesterCheckPlansGone,
		Steps: []resource.TestStep{
			{Config: hclTestPointTesterFixture(name)},
			{
				PreConfig: func() { time.Sleep(testPointTesterSettleDelay) },
				Config:    hclTestPointTesterFixture(name) + hclTestPointTesterResource(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "tester_id", "data.betterado_client_config.current", "owner_id"),
					resource.TestCheckResourceAttrPair(tfNode, "point_id", "data.betterado_test_points.test", "points.0.id"),
					resource.TestCheckResourceAttrSet(tfNode, "tester_display_name"),
					testPointTesterMatchesLive(tfNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{Config: hclTestPointTesterFixture(name) + hclTestPointTesterResource(), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// testPointTesterMatchesLive reads the point straight from the API and compares its tester.
func testPointTesterMatchesLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("testPointTesterMatchesLive: %s not in state", tfNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		planID, planErr := strconv.Atoi(res.Primary.Attributes["plan_id"])
		suiteID, suiteErr := strconv.Atoi(res.Primary.Attributes["suite_id"])
		if planErr != nil || suiteErr != nil {
			return fmt.Errorf("testPointTesterMatchesLive: plan_id %q or suite_id %q is not numeric", res.Primary.Attributes["plan_id"], res.Primary.Attributes["suite_id"])
		}
		pointIDs := res.Primary.Attributes["point_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("testPointTesterMatchesLive: building the client: %w", err)
		}
		identityRef := true
		live, err := clients.TestPlanClient.GetPointsList(context.Background(), testplan.GetPointsListArgs{
			Project: &projectID, PlanId: &planID, SuiteId: &suiteID, TestPointIds: &pointIDs, ReturnIdentityRef: &identityRef,
		})
		if err != nil {
			return fmt.Errorf("testPointTesterMatchesLive: reading the point: %w", err)
		}
		url := fmt.Sprintf("%s/%s/_apis/testplan/Plans/%d/Suites/%d/TestPoint/%s?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, planID, suiteID, pointIDs)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-test-point-tester", url, live)

		if len(live.Value) != 1 || live.Value[0].Tester == nil || live.Value[0].Tester.Id == nil {
			return fmt.Errorf("the service reports no tester on point %s", pointIDs)
		}
		if got, want := *live.Value[0].Tester.Id, res.Primary.Attributes["tester_id"]; !strings.EqualFold(got, want) {
			return fmt.Errorf("the service reports tester %s on point %s, state has %s", got, pointIDs, want)
		}
		return nil
	}
}

// testPointTesterCheckPlansGone asserts every test plan of the state is gone from the service.
func testPointTesterCheckPlansGone(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("testPointTesterCheckPlansGone: building the client: %w", err)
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

// hclTestPointTesterFixture is a plan with a dynamic suite whose query selects one test
// case the configuration also creates: the service lists that case as the suite's point.
func hclTestPointTesterFixture(name string) string {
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

func hclTestPointTesterResource() string {
	return `
data "betterado_client_config" "current" {}

data "betterado_test_points" "test" {
  project_id = data.betterado_project.project.id
  plan_id    = betterado_test_plan.test.id
  suite_id   = betterado_test_suite.test.id
}

resource "betterado_test_point_tester" "test" {
  project_id = data.betterado_project.project.id
  plan_id    = betterado_test_plan.test.id
  suite_id   = betterado_test_suite.test.id
  point_id   = data.betterado_test_points.test.points[0].id
  tester_id  = data.betterado_client_config.current.owner_id
}
`
}
