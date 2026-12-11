//go:build (all || data_test_plan || resource_test_plan) && !exclude_data_test_plan

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccTestPlanDataSource_basic reads a plan through the data source and
// compares every attribute with what the resource wrote and the service holds.
func TestAccTestPlanDataSource_basic(t *testing.T) {
	testPlanRequireLicence(t)
	name := testutils.GenerateResourceName()
	res := "betterado_test_plan.test"
	ds := "data.betterado_test_plan.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTestPlanDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestPlanDataSource(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "id", res, "id"),
					resource.TestCheckResourceAttrPair(ds, "name", res, "name"),
					resource.TestCheckResourceAttr(ds, "description", "described for the data source"),
					resource.TestCheckResourceAttr(ds, "start_date", "2031-02-01T00:00:00Z"),
					resource.TestCheckResourceAttr(ds, "end_date", "2031-03-01T00:00:00Z"),
					resource.TestCheckResourceAttr(ds, "sync_outcome_across_suites", "true"),
					resource.TestCheckResourceAttrPair(ds, "state", res, "state"),
					resource.TestCheckResourceAttrPair(ds, "owner", res, "owner"),
					resource.TestCheckResourceAttrPair(ds, "area_path", res, "area_path"),
					resource.TestCheckResourceAttrPair(ds, "iteration_path", res, "iteration_path"),
					resource.TestCheckResourceAttrPair(ds, "revision", res, "revision"),
					resource.TestCheckResourceAttrPair(ds, "updated_by", res, "updated_by"),
					resource.TestCheckResourceAttrPair(ds, "updated_date", res, "updated_date"),
					resource.TestCheckResourceAttrPair(ds, "root_suite_id", res, "root_suite_id"),
					resource.TestCheckResourceAttrPair(ds, "root_suite_name", res, "root_suite_name"),
					resource.TestCheckResourceAttrSet(ds, "root_suite_name"),
				),
			},
			{Config: hclTestPlanDataSource(name), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func hclTestPlanDataSource(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_test_plan" "test" {
  project_id                 = data.betterado_project.test.id
  name                       = %[1]q
  description                = "described for the data source"
  start_date                 = "2031-02-01T00:00:00Z"
  end_date                   = "2031-03-01T00:00:00Z"
  sync_outcome_across_suites = true
}

data "betterado_test_plan" "test" {
  project_id = data.betterado_project.test.id
  plan_id    = betterado_test_plan.test.id
}
`, name, SharedFixtureProjectName)
}
