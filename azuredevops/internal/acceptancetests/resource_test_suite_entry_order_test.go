//go:build (all || resource_test_suite_entry_order) && !exclude_resource_test_suite_entry_order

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

// testSuiteEntryOrderAccLicenceEnv opts in the tests that need a test plan: creating one
// needs the Basic + Test Plans access level, which the organisation's test identity does
// not hold ("You are not authorized to access this API"), and licences are never bought
// for a test.
const testSuiteEntryOrderAccLicenceEnv = "AZDO_TEST_TESTPLAN_LICENCE"

func testSuiteEntryOrderAccRequireLicence(t *testing.T) {
	t.Helper()
	if os.Getenv(testSuiteEntryOrderAccLicenceEnv) != "1" {
		t.Skip("a test plan needs the Basic + Test Plans access level; " + testSuiteEntryOrderAccLicenceEnv + "=1 not set")
	}
}

// TestAccTestSuiteEntryOrder_basic puts two child suites of a new test plan in a given
// order, swaps them, imports the order and checks the suite entries data source reports the
// same order as the service. A first step records the order the suite has before the resource
// exists, and the last step removes the resource and reads the order back through the API: destroy
// must have put the recorded order back.
func TestAccTestSuiteEntryOrder_basic(t *testing.T) {
	testSuiteEntryOrderAccRequireLicence(t)
	name := testutils.GenerateResourceName()
	node := "betterado_test_suite_entry_order.test"
	entries := "data.betterado_test_suite_entries.test"
	var prior []string // the ids of the root suite's entries, in the order it had before the resource

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testSuiteEntryOrderAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				// The plan and its two suites, without the order resource: record the order they have.
				Config: hclTestSuiteEntryOrderBase(name),
				Check:  testSuiteEntryOrderAccRecordPrior(&prior),
			},
			{
				Config: hclTestSuiteEntryOrder(name, "first", "second"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "entries.#", "2"),
					resource.TestCheckResourceAttrPair(node, "entries.0.id", "betterado_test_suite.first", "id"),
					resource.TestCheckResourceAttr(node, "entries.0.entry_type", "suite"),
					resource.TestCheckResourceAttrPair(node, "entries.1.id", "betterado_test_suite.second", "id"),
					testSuiteEntryOrderAccCheckLive(node, []string{"first", "second"}),
					resource.TestCheckResourceAttr(entries, "entries.#", "2"),
					resource.TestCheckResourceAttrPair(entries, "entries.0.id", "betterado_test_suite.first", "id"),
					resource.TestCheckResourceAttrPair(entries, "entries.1.id", "betterado_test_suite.second", "id"),
				),
			},
			{Config: hclTestSuiteEntryOrder(name, "first", "second"), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hclTestSuiteEntryOrder(name, "second", "first"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "entries.0.id", "betterado_test_suite.second", "id"),
					resource.TestCheckResourceAttrPair(node, "entries.1.id", "betterado_test_suite.first", "id"),
					testSuiteEntryOrderAccCheckLive(node, []string{"second", "first"}),
					resource.TestCheckResourceAttrPair(entries, "entries.0.id", "betterado_test_suite.second", "id"),
				),
			},
			{Config: hclTestSuiteEntryOrder(name, "second", "first"), PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: node, ImportState: true, ImportStateVerify: true},
			{
				// The order resource is destroyed; the plan and its suites stay.
				Config: hclTestSuiteEntryOrderBase(name),
				Check:  testSuiteEntryOrderAccCheckPriorRestored(&prior),
			},
		},
	})
}

// hclTestSuiteEntryOrderBase declares a plan with two child suites of its root suite. The second
// suite is created after the first, so the service lists them in that order.
func hclTestSuiteEntryOrderBase(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_test_plan" "test" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
}

resource "betterado_test_suite" "first" {
  project_id      = data.betterado_project.project.id
  plan_id         = betterado_test_plan.test.id
  parent_suite_id = betterado_test_plan.test.root_suite_id
  name            = "%[2]s-first"
  suite_type      = "staticTestSuite"
}

resource "betterado_test_suite" "second" {
  project_id      = data.betterado_project.project.id
  plan_id         = betterado_test_plan.test.id
  parent_suite_id = betterado_test_plan.test.root_suite_id
  name            = "%[2]s-second"
  suite_type      = "staticTestSuite"
  depends_on      = [betterado_test_suite.first]
}
`, SharedFixtureProjectName, name)
}

// hclTestSuiteEntryOrder declares the base, the order of the two suites ("first" or "second"
// first), and the suite entries data source over them.
func hclTestSuiteEntryOrder(name, firstInOrder, secondInOrder string) string {
	return hclTestSuiteEntryOrderBase(name) + fmt.Sprintf(`
resource "betterado_test_suite_entry_order" "test" {
  project_id = data.betterado_project.project.id
  suite_id   = betterado_test_plan.test.root_suite_id

  entries = [
    {
      id         = betterado_test_suite.%[1]s.id
      entry_type = "suite"
    },
    {
      id         = betterado_test_suite.%[2]s.id
      entry_type = "suite"
    },
  ]
}

data "betterado_test_suite_entries" "test" {
  project_id = data.betterado_project.project.id
  suite_id   = betterado_test_plan.test.root_suite_id
  entry_type = "suite"
  depends_on = [betterado_test_suite_entry_order.test]
}
`, firstInOrder, secondInOrder)
}

// testSuiteEntryOrderAccLiveOrder reads the ids of the root suite's entries of the plan in state,
// in the order the service lists them.
func testSuiteEntryOrderAccLiveOrder(s *terraform.State) ([]string, error) {
	plan, ok := s.RootModule().Resources["betterado_test_plan.test"]
	if !ok {
		return nil, fmt.Errorf("betterado_test_plan.test not found in state")
	}
	projectID := plan.Primary.Attributes["project_id"]
	suiteID, err := strconv.Atoi(plan.Primary.Attributes["root_suite_id"])
	if err != nil {
		return nil, fmt.Errorf("root_suite_id: %w", err)
	}
	clients, err := getDirectClient()
	if err != nil {
		return nil, err
	}
	entries, err := clients.TestPlanClient.GetSuiteEntries(context.Background(), testplan.GetSuiteEntriesArgs{Project: &projectID, SuiteId: &suiteID})
	if err != nil {
		return nil, fmt.Errorf("GetSuiteEntries: %w", err)
	}
	listed := append([]testplan.SuiteEntry(nil), *entries...)
	sort.SliceStable(listed, func(i, j int) bool { return *listed[i].SequenceNumber < *listed[j].SequenceNumber })
	order := make([]string, 0, len(listed))
	for _, e := range listed {
		order = append(order, strconv.Itoa(*e.Id))
	}
	return order, nil
}

// testSuiteEntryOrderAccRecordPrior stores the order the root suite has before the resource exists.
func testSuiteEntryOrderAccRecordPrior(prior *[]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		order, err := testSuiteEntryOrderAccLiveOrder(s)
		if err != nil {
			return err
		}
		if len(order) != 2 {
			return fmt.Errorf("the root suite lists %d entries, want 2", len(order))
		}
		*prior = order
		return nil
	}
}

// testSuiteEntryOrderAccCheckPriorRestored reads the order back through the API after the order
// resource is destroyed and compares it with the recorded one.
func testSuiteEntryOrderAccCheckPriorRestored(prior *[]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if len(*prior) == 0 {
			return fmt.Errorf("the order before the resource was not recorded")
		}
		return testutils.EventuallyGone(func() error {
			order, err := testSuiteEntryOrderAccLiveOrder(s)
			if err != nil {
				return err
			}
			if strings.Join(order, ",") != strings.Join(*prior, ",") {
				return fmt.Errorf("the suite lists %v after destroy, it listed %v before the resource adopted its order", order, *prior)
			}
			return nil
		})
	}
}

// testSuiteEntryOrderAccCheckLive reads the suite's entries from the service and compares
// their order with the suites named (by their state ids).
func testSuiteEntryOrderAccCheckLive(node string, order []string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		projectID := rs.Primary.Attributes["project_id"]
		suiteID, err := strconv.Atoi(rs.Primary.Attributes["suite_id"])
		if err != nil {
			return fmt.Errorf("suite_id: %w", err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		entries, err := clients.TestPlanClient.GetSuiteEntries(context.Background(), testplan.GetSuiteEntriesArgs{Project: &projectID, SuiteId: &suiteID})
		if err != nil {
			return fmt.Errorf("GetSuiteEntries: %w", err)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/testplan/SuiteEntry/%d?api-version=7.1-preview.1", orgURL, projectID, suiteID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-test-suite-entry-order", url, entries)

		listed := append([]testplan.SuiteEntry(nil), *entries...)
		sort.SliceStable(listed, func(i, j int) bool { return *listed[i].SequenceNumber < *listed[j].SequenceNumber })
		if len(listed) != len(order) {
			return fmt.Errorf("the suite holds %d entries, want %d", len(listed), len(order))
		}
		for i, key := range order {
			want := s.RootModule().Resources["betterado_test_suite."+key].Primary.ID
			if got := strconv.Itoa(*listed[i].Id); got != want {
				return fmt.Errorf("entry %d is suite %s, want suite %s (%s)", i, got, want, key)
			}
		}
		return nil
	}
}

func testSuiteEntryOrderAccCheckDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_test_suite_entry_order" {
			continue
		}
		projectID := rs.Primary.Attributes["project_id"]
		suiteID, err := strconv.Atoi(rs.Primary.Attributes["suite_id"])
		if err != nil {
			return fmt.Errorf("suite_id %q: %w", rs.Primary.Attributes["suite_id"], err)
		}
		// Destroying the order leaves the suite alone; the suite goes with its plan.
		if err := testutils.EventuallyGone(func() error {
			entries, err := clients.TestPlanClient.GetSuiteEntries(context.Background(), testplan.GetSuiteEntriesArgs{Project: &projectID, SuiteId: &suiteID})
			if err != nil {
				if strings.Contains(err.Error(), "404") || strings.Contains(strings.ToLower(err.Error()), "not found") {
					return nil
				}
				return fmt.Errorf("reading the entries of suite %d after destroy: %w", suiteID, err)
			}
			if entries != nil && len(*entries) > 0 {
				return fmt.Errorf("suite %d still lists %d entries after destroy", suiteID, len(*entries))
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}
