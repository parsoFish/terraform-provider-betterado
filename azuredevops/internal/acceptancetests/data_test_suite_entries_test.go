//go:build (all || data_test_suite_entries) && !exclude_data_test_suite_entries

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataTestSuiteEntries_basic lists the entries of the root suite of a new test plan
// holding two child suites, in full and filtered by entry type.
func TestAccDataTestSuiteEntries_basic(t *testing.T) {
	testSuitesAccRequireLicence(t)
	name := testutils.GenerateResourceName()
	all := "data.betterado_test_suite_entries.all"
	cases := "data.betterado_test_suite_entries.cases"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testSuitesAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestSuiteEntriesData(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(all, "entries.#", "2"),
					resource.TestCheckResourceAttr(all, "entries.0.entry_type", "suite"),
					resource.TestCheckResourceAttrSet(all, "entries.0.sequence_number"),
					resource.TestCheckResourceAttrPair(all, "entries.0.suite_id", "betterado_test_plan.test", "root_suite_id"),
					resource.TestCheckTypeSetElemAttrPair(all, "entries.*.id", "betterado_test_suite.first", "id"),
					resource.TestCheckTypeSetElemAttrPair(all, "entries.*.id", "betterado_test_suite.second", "id"),
					resource.TestCheckResourceAttr(cases, "entries.#", "0"),
				),
			},
			{Config: hclTestSuiteEntriesData(name), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func hclTestSuiteEntriesData(name string) string {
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
}

data "betterado_test_suite_entries" "all" {
  project_id = data.betterado_project.project.id
  suite_id   = betterado_test_plan.test.root_suite_id
  depends_on = [betterado_test_suite.first, betterado_test_suite.second]
}

data "betterado_test_suite_entries" "cases" {
  project_id = data.betterado_project.project.id
  suite_id   = betterado_test_plan.test.root_suite_id
  entry_type = "testCase"
  depends_on = [betterado_test_suite.first, betterado_test_suite.second]
}
`, SharedFixtureProjectName, name)
}
