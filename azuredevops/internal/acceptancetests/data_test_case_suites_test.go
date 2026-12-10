//go:build (all || data_test_case_suites) && !exclude_data_test_case_suites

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

// Terraform variables that carry the id of the test case a test created.
const (
	dataTestCaseSuitesNoneVar  = "test08_case_suites_none_case_id"
	dataTestCaseSuitesInSuiteV = "test08_case_suites_in_suite_case_id"
)

// TestAccDataTestCaseSuites_noSuites looks up the suites of a test case that is in none.
func TestAccDataTestCaseSuites_noSuites(t *testing.T) {
	title := testutils.GenerateResourceName()
	ds := "data.betterado_test_case_suites.test"
	var caseID int

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
			caseID = dataTest08SetupTestCase(t, dataTestCaseSuitesNoneVar, title)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataTestCaseSuitesNone(),
				Check: resource.ComposeTestCheckFunc(
					func(s *terraform.State) error {
						return resource.TestCheckResourceAttr(ds, "id", strconv.Itoa(caseID))(s)
					},
					func(s *terraform.State) error {
						return resource.TestCheckResourceAttr(ds, "test_case_id", strconv.Itoa(caseID))(s)
					},
					resource.TestCheckResourceAttr(ds, "suites.#", "0"),
					dataTestCaseSuitesCaptureEvidence(&caseID),
				),
			},
			{Config: hclDataTestCaseSuitesNone(), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccDataTestCaseSuites_inSuite adds a test case to a suite and finds the suite by the case.
// It needs a credential that can create test plans (see dataTest08TestPlansWriteEnv).
func TestAccDataTestCaseSuites_inSuite(t *testing.T) {
	dataTest08SkipWithoutTestPlansWrite(t)
	name := testutils.GenerateResourceName()
	ds := "data.betterado_test_case_suites.test"
	var projectID string
	var planID, suiteID, caseID int

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
			caseID = dataTest08SetupTestCase(t, dataTestCaseSuitesInSuiteV, name+"-case")
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataTestCaseSuitesFixture(name, false),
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
				Config:    hclDataTestCaseSuitesFixture(name, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "suites.#", "1"),
					resource.TestCheckResourceAttrPair(ds, "suites.0.id", "betterado_test_suite.suite", "id"),
					resource.TestCheckResourceAttr(ds, "suites.0.name", name+"-suite"),
					resource.TestCheckResourceAttr(ds, "suites.0.suite_type", "staticTestSuite"),
					resource.TestCheckResourceAttrPair(ds, "suites.0.plan_id", "betterado_test_plan.plan", "id"),
					resource.TestCheckResourceAttrPair(ds, "suites.0.parent_suite_id", "betterado_test_plan.plan", "root_suite_id"),
				),
			},
		},
	})
}

func hclDataTestCaseSuitesNone() string {
	return fmt.Sprintf(`
variable "%[1]s" {
  type = number
}

data "betterado_test_case_suites" "test" {
  test_case_id = var.%[1]s
}
`, dataTestCaseSuitesNoneVar)
}

func hclDataTestCaseSuitesFixture(name string, withData bool) string {
	cfg := fmt.Sprintf(`
variable "%[3]s" {
  type = number
}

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
`, name, SharedFixtureProjectName, dataTestCaseSuitesInSuiteV)
	if withData {
		cfg += fmt.Sprintf(`
data "betterado_test_case_suites" "test" {
  test_case_id = var.%s
}
`, dataTestCaseSuitesInSuiteV)
	}
	return cfg
}

// dataTestCaseSuitesCaptureEvidence records the live reverse-lookup GET.
func dataTestCaseSuitesCaptureEvidence(caseID *int) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the direct client: %w", err)
		}
		suites, err := clients.TestPlanClient.GetSuitesByTestCaseId(context.Background(), testplan.GetSuitesByTestCaseIdArgs{TestCaseId: caseID})
		if err != nil {
			return fmt.Errorf("looking up the suites of test case %d: %w", *caseID, err)
		}
		url := fmt.Sprintf("%s/_apis/testplan/Suites?testCaseId=%d&api-version=7.1", dataTest08OrgURL(), *caseID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-case-suites", url, suites)
		return nil
	}
}
