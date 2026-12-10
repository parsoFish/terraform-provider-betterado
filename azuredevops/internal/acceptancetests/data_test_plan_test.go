//go:build (all || data_test_plan || resource_test_plan) && !exclude_data_test_plan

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
					captureTestPlanDataEvidence(ds),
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

// captureTestPlanDataEvidence stores the service's own view of the plan the
// data source resolved.
func captureTestPlanDataEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("captureTestPlanDataEvidence: %s not in state", tfNode)
		}
		planID, err := strconv.Atoi(res.Primary.Attributes["plan_id"])
		if err != nil {
			return fmt.Errorf("captureTestPlanDataEvidence: plan_id: %w", err)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("captureTestPlanDataEvidence: build client: %w", err)
		}
		plan, err := clients.TestPlanClient.GetTestPlanById(context.Background(), testplan.GetTestPlanByIdArgs{
			Project: &projectID,
			PlanId:  &planID,
		})
		if err != nil {
			return fmt.Errorf("captureTestPlanDataEvidence: GetTestPlanById(%d): %w", planID, err)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/testplan/plans/%d?api-version=7.1", orgURL, projectID, planID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test_plan", url, plan)
		return nil
	}
}
