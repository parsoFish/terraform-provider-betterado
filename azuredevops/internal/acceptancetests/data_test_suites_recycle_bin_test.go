//go:build (all || data_test_suites_recycle_bin) && !exclude_data_test_suites_recycle_bin

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testrecyclebin"
)

// TestAccDataTestSuitesRecycleBin_basic reads the project's recycle bin. Other runs may
// have deleted suites, so the test asserts the read works and the list is present, and that
// a plan that never existed is reported as an error rather than an empty list.
func TestAccDataTestSuitesRecycleBin_basic(t *testing.T) {
	ds := "data.betterado_test_suites_recycle_bin.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataTestSuitesRecycleBin(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(ds, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(ds, "suites.#"),
					dataTestSuitesRecycleBinCaptureEvidence(ds),
				),
			},
			{Config: hclDataTestSuitesRecycleBin(""), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config:      hclDataTestSuitesRecycleBin("plan_id = 2147483000"),
				ExpectError: regexp.MustCompile(`(?i)not found`),
			},
		},
	})
}

// TestAccDataTestSuitesRecycleBin_deletedPlan deletes a plan with a suite and reads the
// suites of the deleted plan from the recycle bin. It needs a credential that can create
// test plans (see dataTest08TestPlansWriteEnv).
func TestAccDataTestSuitesRecycleBin_deletedPlan(t *testing.T) {
	dataTest08SkipWithoutTestPlansWrite(t)
	name := testutils.GenerateResourceName()
	ds := "data.betterado_test_suites_recycle_bin.test"
	var planID int

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataTestSuitesRecycleBinPlan(name),
				Check: func(s *terraform.State) (err error) {
					planID, err = dataTest08ResourceInt(s, "betterado_test_plan.plan")
					return err
				},
			},
			// The plan and its suite are destroyed by this step.
			{Config: hclDataTestSuitesRecycleBinProject()},
			{
				// The deleted plan's id reaches the config through a variable set after step 1.
				PreConfig: func() {
					if err := os.Setenv(dataTestSuitesRecycleBinPlanVar, strconv.Itoa(planID)); err != nil {
						t.Fatalf("setting %s: %v", dataTestSuitesRecycleBinPlanVar, err)
					}
					t.Cleanup(func() { _ = os.Unsetenv(dataTestSuitesRecycleBinPlanVar) })
				},
				Config: hclDataTestSuitesRecycleBinDeleted(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckTypeSetElemNestedAttrs(ds, "suites.*", map[string]string{"name": name + "-suite"}),
				),
			},
		},
	})
}

func hclDataTestSuitesRecycleBin(extra string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_test_suites_recycle_bin" "test" {
  project_id = data.betterado_project.project.id
  %[2]s
}
`, SharedFixtureProjectName, extra)
}

func hclDataTestSuitesRecycleBinProject() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}
`, SharedFixtureProjectName)
}

func hclDataTestSuitesRecycleBinPlan(name string) string {
	return hclDataTestSuitesRecycleBinProject() + fmt.Sprintf(`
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
`, name)
}

// dataTestSuitesRecycleBinPlanVar is the environment variable (TF_VAR_ prefix) that
// carries the id of the deleted plan into the config of the last step.
const dataTestSuitesRecycleBinPlanVar = "TF_VAR_test08_deleted_plan_id"

// hclDataTestSuitesRecycleBinDeleted reads the recycle bin of the plan named by the variable.
func hclDataTestSuitesRecycleBinDeleted() string {
	return hclDataTestSuitesRecycleBinProject() + `
variable "test08_deleted_plan_id" {
  type = number
}

data "betterado_test_suites_recycle_bin" "test" {
  project_id = data.betterado_project.project.id
  plan_id    = var.test08_deleted_plan_id
}
`
}

// dataTestSuitesRecycleBinCaptureEvidence records the live recycle bin GET.
func dataTestSuitesRecycleBinCaptureEvidence(ds string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[ds]
		if !ok {
			return fmt.Errorf("data source %s not found in state", ds)
		}
		projectID := rs.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the direct client: %w", err)
		}
		suites, err := clients.TestRecycleBinClient.ListDeletedTestSuites(context.Background(), testrecyclebin.ListArgs{Project: projectID})
		if err != nil {
			return fmt.Errorf("listing deleted test suites: %w", err)
		}
		url := fmt.Sprintf("%s/%s/_apis/testplan/recycleBin/TestSuite?api-version=7.2-preview", dataTest08OrgURL(), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-suites-recycle-bin", url, suites)
		return nil
	}
}
