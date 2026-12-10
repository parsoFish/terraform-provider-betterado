//go:build (all || data_test_cases) && !exclude_data_test_cases

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// dataTestCasesCaseVar is the Terraform variable that carries the id of the test case.
const dataTestCasesCaseVar = "test08_cases_case_id"

// TestAccDataTestCases_inSuite adds a test case to a suite and reads the suite's test cases.
// It needs a credential that can create test plans (see dataTest08TestPlansWriteEnv).
func TestAccDataTestCases_inSuite(t *testing.T) {
	dataTest08SkipWithoutTestPlansWrite(t)
	name := testutils.GenerateResourceName()
	ds := "data.betterado_test_cases.test"
	var projectID string
	var planID, suiteID, caseID int

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
			caseID = dataTest08SetupTestCase(t, dataTestCasesCaseVar, name+"-case")
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataTestCasesFixture(name, false),
				Check: func(s *terraform.State) (err error) {
					rs, ok := s.RootModule().Resources["betterado_test_suite.suite"]
					if !ok {
						return fmt.Errorf("test suite not found in state")
					}
					projectID = rs.Primary.Attributes["project_id"]
					if planID, err = dataTest08ResourceInt(s, "betterado_test_plan.plan"); err != nil {
						return err
					}
					suiteID, err = dataTest08ResourceInt(s, "betterado_test_suite.suite")
					return err
				},
			},
			{
				PreConfig: func() { dataTest08AddTestCaseToSuite(t, projectID, planID, suiteID, caseID) },
				Config:    hclDataTestCasesFixture(name, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "test_cases.#", "1"),
					func(s *terraform.State) error {
						return resource.TestCheckResourceAttr(ds, "test_cases.0.work_item_id", strconv.Itoa(caseID))(s)
					},
					resource.TestCheckResourceAttr(ds, "test_cases.0.work_item_name", name+"-case"),
					resource.TestCheckResourceAttrSet(ds, "test_cases.0.order"),
					resource.TestCheckResourceAttrSet(ds, "test_cases.0.point_assignments.#"),
					dataTestCasesCaptureEvidence(&projectID, &planID, &suiteID),
				),
			},
		},
	})
}

func hclDataTestCasesFixture(name string, withData bool) string {
	cfg := fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[2]q
}

resource "betterado_test_plan" "plan" {
  project_id = data.betterado_project.project.id
  name       = %[1]q
}

resource "betterado_test_suite" "suite" {
  project_id      = data.betterado_project.project.id
  plan_id         = betterado_test_plan.plan.id
  parent_suite_id = betterado_test_plan.plan.root_suite_id
  name            = "%[1]s-suite"
  suite_type      = "staticTestSuite"
}
`, name, SharedFixtureProjectName)
	if withData {
		cfg += `
data "betterado_test_cases" "test" {
  project_id = data.betterado_project.project.id
  plan_id    = betterado_test_plan.plan.id
  suite_id   = betterado_test_suite.suite.id
}
`
	}
	return cfg
}

// dataTestCasesCaptureEvidence records the live list GET while the suite still exists.
func dataTestCasesCaptureEvidence(projectID *string, planID, suiteID *int) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the direct client: %w", err)
		}
		cases, err := clients.TestPlanClient.GetTestCaseList(context.Background(), testplan.GetTestCaseListArgs{Project: projectID, PlanId: planID, SuiteId: suiteID})
		if err != nil {
			return fmt.Errorf("listing the test cases of suite %d: %w", *suiteID, err)
		}
		url := fmt.Sprintf("%s/%s/_apis/testplan/Plans/%d/Suites/%d/TestCase?api-version=7.1", dataTest08OrgURL(), *projectID, *planID, *suiteID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-cases", url, cases)
		return nil
	}
}
