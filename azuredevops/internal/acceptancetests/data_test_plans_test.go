//go:build (all || data_test_plans) && !exclude_data_test_plans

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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// testPlansLicenceEnvVar opts in to the tests that create a test plan: the service
// refuses plan creation ("You are not authorized to access this API") unless the PAT
// owner holds the Basic + Test Plans access level, a paid licence these tests never buy.
const testPlansLicenceEnvVar = "AZDO_TEST_TESTPLAN_LICENCE"

// TestAccTestPlansData_basic lists the test plans of the shared fixture project and
// compares the count with what the service returns, with and without the filters.
func TestAccTestPlansData_basic(t *testing.T) {
	all := "data.betterado_test_plans.all"
	active := "data.betterado_test_plans.active"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTestPlansData(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(all, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(all, "plans.#"),
					resource.TestCheckResourceAttr(active, "filter_active_plans", "true"),
					resource.TestCheckResourceAttr(active, "include_plan_details", "true"),
					resource.TestCheckResourceAttrSet(active, "plans.#"),
					testPlansCountMatchesLive(all, false),
					testPlansCountMatchesLive(active, true),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{Config: hclTestPlansData(), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccTestPlansData_withPlan creates a plan and finds it, with its details, in the
// list. It needs the Basic + Test Plans access level (AZDO_TEST_TESTPLAN_LICENCE=1).
func TestAccTestPlansData_withPlan(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "data.betterado_test_plans.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testPlansRequireLicence(t)
			testutils.PreCheck(t, nil)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testPlansCheckPlansGone,
		Steps: []resource.TestStep{
			{
				Config: hclTestPlansDataWithPlan(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "plans.#"),
					testPlansListHasPlan(tfNode, "betterado_test_plan.test", name),
					testPlansCountMatchesLive(tfNode, false),
				),
			},
			{Config: hclTestPlansDataWithPlan(name), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func testPlansRequireLicence(t *testing.T) {
	t.Helper()
	if os.Getenv(testPlansLicenceEnvVar) == "" {
		t.Skipf("creating a test plan needs the Basic + Test Plans access level; %s not set", testPlansLicenceEnvVar)
	}
}

// testPlansCountMatchesLive lists the plans straight from the API with the filters the
// data source was given and compares the count.
func testPlansCountMatchesLive(tfNode string, activeOnly bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("testPlansCountMatchesLive: %s not in state", tfNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("testPlansCountMatchesLive: building the client: %w", err)
		}
		args := testplan.GetTestPlansArgs{Project: &projectID}
		if activeOnly {
			yes := true
			args.FilterActivePlans = &yes
			args.IncludePlanDetails = &yes
		}
		live := 0
		for {
			page, err := clients.TestPlanClient.GetTestPlans(context.Background(), args)
			if err != nil {
				return fmt.Errorf("testPlansCountMatchesLive: listing the plans: %w", err)
			}
			live += len(page.Value)
			if page.ContinuationToken == "" {
				break
			}
			token := page.ContinuationToken
			args.ContinuationToken = &token
		}
		url := fmt.Sprintf("%s/%s/_apis/testplan/Plans?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-plans", url, map[string]int{"count": live})

		if got := res.Primary.Attributes["plans.#"]; got != strconv.Itoa(live) {
			return fmt.Errorf("data source lists %s test plans, the service %d", got, live)
		}
		return nil
	}
}

// testPlansListHasPlan finds the created plan by id in the list and asserts its fields.
func testPlansListHasPlan(tfNode, planNode, name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		list := s.RootModule().Resources[tfNode]
		plan := s.RootModule().Resources[planNode]
		if list == nil || plan == nil {
			return fmt.Errorf("testPlansListHasPlan: %s or %s not in state", tfNode, planNode)
		}
		n, err := strconv.Atoi(list.Primary.Attributes["plans.#"])
		if err != nil {
			return fmt.Errorf("testPlansListHasPlan: plans.# is %q", list.Primary.Attributes["plans.#"])
		}
		for i := 0; i < n; i++ {
			prefix := fmt.Sprintf("plans.%d.", i)
			if list.Primary.Attributes[prefix+"id"] != plan.Primary.ID {
				continue
			}
			if got := list.Primary.Attributes[prefix+"name"]; got != name {
				return fmt.Errorf("%sname is %q, want %q", prefix, got, name)
			}
			if got, want := list.Primary.Attributes[prefix+"root_suite_id"], plan.Primary.Attributes["root_suite_id"]; got != want {
				return fmt.Errorf("%sroot_suite_id is %q, want %q", prefix, got, want)
			}
			return nil
		}
		return fmt.Errorf("test plan %s is not in the data source's %d plans", plan.Primary.ID, n)
	}
}

// testPlansCheckPlansGone asserts every test plan of the state is gone from the service.
func testPlansCheckPlansGone(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("testPlansCheckPlansGone: building the client: %w", err)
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

func hclTestPlansData() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_test_plans" "all" {
  project_id = data.betterado_project.project.id
}

data "betterado_test_plans" "active" {
  project_id           = data.betterado_project.project.id
  filter_active_plans  = true
  include_plan_details = true
}
`, SharedFixtureProjectName)
}

func hclTestPlansDataWithPlan(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_test_plan" "test" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
}

data "betterado_test_plans" "test" {
  project_id           = data.betterado_project.project.id
  include_plan_details = true
  depends_on           = [betterado_test_plan.test]
}
`, SharedFixtureProjectName, name)
}
