//go:build (all || resource_test_suite_test_case) && !exclude_resource_test_suite_test_case

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// testSuiteTestCaseAccLicenceEnv opts in the tests that need a test plan: creating one
// needs the Basic + Test Plans access level, which the organisation's test identity
// does not hold ("You are not authorized to access this API"), and licences are never
// bought for a test.
const testSuiteTestCaseAccLicenceEnv = "AZDO_TEST_TESTPLAN_LICENCE"

func testSuiteTestCaseAccRequireLicence(t *testing.T) {
	t.Helper()
	if os.Getenv(testSuiteTestCaseAccLicenceEnv) != "1" {
		t.Skip("a test plan needs the Basic + Test Plans access level; " + testSuiteTestCaseAccLicenceEnv + "=1 not set")
	}
}

// TestAccTestSuiteTestCase_basic puts a test case in the root suite of a new test plan
// with one configuration, changes the configurations, imports the membership, and
// checks that destroying it takes the test case out of the suite and leaves the work item.
func TestAccTestSuiteTestCase_basic(t *testing.T) {
	testSuiteTestCaseAccRequireLicence(t)
	name := testutils.GenerateResourceName()
	tfNode := "betterado_test_suite_test_case.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testSuiteTestCaseAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestSuiteTestCase(name, `[betterado_test_configuration.first.id]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrPair(tfNode, "test_case_id", "betterado_workitem.test", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "suite_id", "betterado_test_plan.test", "root_suite_id"),
					resource.TestCheckResourceAttr(tfNode, "point_assignment_configuration_ids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(tfNode, "point_assignment_configuration_ids.*", "betterado_test_configuration.first", "id"),
					testSuiteTestCaseAccCheckLive(tfNode, 1),
				),
			},
			{Config: hclTestSuiteTestCase(name, `[betterado_test_configuration.first.id]`), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hclTestSuiteTestCase(name, `[betterado_test_configuration.first.id, betterado_test_configuration.second.id]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "point_assignment_configuration_ids.#", "2"),
					resource.TestCheckTypeSetElemAttrPair(tfNode, "point_assignment_configuration_ids.*", "betterado_test_configuration.second", "id"),
					testSuiteTestCaseAccCheckLive(tfNode, 2),
				),
			},
			{Config: hclTestSuiteTestCase(name, `[betterado_test_configuration.first.id, betterado_test_configuration.second.id]`), PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: tfNode, ImportState: true, ImportStateVerify: true},
		},
	})
}

// testSuiteTestCaseAccEntry reads the suite's entry for the membership in a state node.
func testSuiteTestCaseAccEntry(attrs map[string]string) (*testplan.TestCase, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, err
	}
	planID, err := strconv.Atoi(attrs["plan_id"])
	if err != nil {
		return nil, fmt.Errorf("plan_id %q: %w", attrs["plan_id"], err)
	}
	suiteID, err := strconv.Atoi(attrs["suite_id"])
	if err != nil {
		return nil, fmt.Errorf("suite_id %q: %w", attrs["suite_id"], err)
	}
	projectID, testCaseID := attrs["project_id"], attrs["test_case_id"]
	list, err := clients.TestPlanClient.GetTestCase(context.Background(), testplan.GetTestCaseArgs{
		Project: &projectID, PlanId: &planID, SuiteId: &suiteID, TestCaseId: &testCaseID,
	})
	if err != nil {
		return nil, err
	}
	if list != nil {
		for i := range *list {
			if wi := (*list)[i].WorkItem; wi != nil && wi.Id != nil && strconv.Itoa(*wi.Id) == testCaseID {
				return &(*list)[i], nil
			}
		}
	}
	return nil, nil
}

// testSuiteTestCaseAccCheckLive reads the membership straight from the API.
func testSuiteTestCaseAccCheckLive(tfNode string, configurations int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		entry, err := testSuiteTestCaseAccEntry(res.Primary.Attributes)
		if err != nil {
			return fmt.Errorf("reading the suite test case: %w", err)
		}
		if entry == nil {
			return fmt.Errorf("the suite does not hold test case %s", res.Primary.Attributes["test_case_id"])
		}
		seen := map[int]bool{}
		if entry.PointAssignments != nil {
			for _, point := range *entry.PointAssignments {
				if point.ConfigurationId != nil {
					seen[*point.ConfigurationId] = true
				}
			}
		}
		if len(seen) != configurations {
			ids := make([]int, 0, len(seen))
			for id := range seen {
				ids = append(ids, id)
			}
			sort.Ints(ids)
			return fmt.Errorf("the service holds configurations %v, want %d of them", ids, configurations)
		}
		attrs := res.Primary.Attributes
		url := fmt.Sprintf("%s/%s/_apis/testplan/Plans/%s/Suites/%s/TestCase/%s?api-version=7.1-preview.3",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), attrs["project_id"], attrs["plan_id"], attrs["suite_id"], attrs["test_case_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-test-suite-test-case", url, entry)
		return nil
	}
}

func testSuiteTestCaseAccCheckDestroyed(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_test_suite_test_case" {
			continue
		}
		attrs := res.Primary.Attributes
		if err := testutils.EventuallyGone(func() error {
			entry, err := testSuiteTestCaseAccEntry(attrs)
			if err != nil {
				if strings.Contains(err.Error(), "404") || strings.Contains(err.Error(), "not found") {
					return nil
				}
				return fmt.Errorf("reading test case %s after destroy: %w", attrs["test_case_id"], err)
			}
			if entry != nil {
				return fmt.Errorf("test case %s is still in suite %s after destroy", attrs["test_case_id"], attrs["suite_id"])
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func hclTestSuiteTestCase(name, configurationIDs string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[3]q
}

resource "betterado_test_plan" "test" {
  project_id = data.betterado_project.project.id
  name       = %[1]q
}

resource "betterado_test_configuration" "first" {
  project_id = data.betterado_project.project.id
  name       = "%[1]s-first"
  values     = { "Browser" = "Chrome" }
}

resource "betterado_test_configuration" "second" {
  project_id = data.betterado_project.project.id
  name       = "%[1]s-second"
  values     = { "Browser" = "Firefox" }
}

resource "betterado_workitem" "test" {
  project_id = data.betterado_project.project.id
  title      = %[1]q
  type       = "Test Case"
}

resource "betterado_test_suite_test_case" "test" {
  project_id                         = data.betterado_project.project.id
  plan_id                            = betterado_test_plan.test.id
  suite_id                           = betterado_test_plan.test.root_suite_id
  test_case_id                       = betterado_workitem.test.id
  point_assignment_configuration_ids = %[2]s
}
`, name, configurationIDs, SharedFixtureProjectName)
}
