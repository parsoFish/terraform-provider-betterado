//go:build (all || data_test_suite) && !exclude_data_test_suite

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

// TestAccDataTestSuite_basic reads a suite by ID and by name, and the parent
// of a child suite (children, has_children).
func TestAccDataTestSuite_basic(t *testing.T) {
	testSuiteRequireLicence(t)
	name := testutils.GenerateResourceName()
	byID := "data.betterado_test_suite.by_id"
	byName := "data.betterado_test_suite.by_name"
	parent := "data.betterado_test_suite.parent"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTestSuiteDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataTestSuite(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(byID, "id", "betterado_test_suite.test", "id"),
					resource.TestCheckResourceAttr(byID, "name", name+"-suite"),
					resource.TestCheckResourceAttr(byID, "suite_type", "staticTestSuite"),
					resource.TestCheckResourceAttrPair(byID, "parent_suite_id", "betterado_test_plan.test", "root_suite_id"),
					resource.TestCheckResourceAttrPair(byID, "plan_name", "betterado_test_plan.test", "name"),
					resource.TestCheckResourceAttrPair(byID, "revision", "betterado_test_suite.test", "revision"),
					resource.TestCheckResourceAttrPair(byName, "suite_id", "betterado_test_suite.test", "id"),
					resource.TestCheckResourceAttrPair(byName, "last_updated_by", "betterado_test_suite.test", "last_updated_by"),
					resource.TestCheckResourceAttr(parent, "has_children", "true"),
					resource.TestCheckResourceAttr(parent, "children.#", "1"),
					resource.TestCheckResourceAttrPair(parent, "children.0.id", "betterado_test_suite.child", "id"),
					resource.TestCheckResourceAttr(parent, "children.0.name", name+"-child"),
					captureTestSuiteDataEvidence(byID),
				),
			},
		},
	})
}

func hclDataTestSuite(name string) string {
	return hclTestSuiteBasic(name) + fmt.Sprintf(`
resource "betterado_test_suite" "child" {
  project_id      = data.betterado_project.test.id
  plan_id         = betterado_test_plan.suite_parent.id
  parent_suite_id = betterado_test_suite.test.id
  name            = "%[1]s-child"
  suite_type      = "staticTestSuite"
}

data "betterado_test_suite" "by_id" {
  project_id = data.betterado_project.test.id
  plan_id    = betterado_test_plan.suite_parent.id
  suite_id   = betterado_test_suite.test.id
}

data "betterado_test_suite" "by_name" {
  project_id = data.betterado_project.test.id
  plan_id    = betterado_test_plan.suite_parent.id
  name       = betterado_test_suite.test.name
  suite_type = "staticTestSuite"
}

data "betterado_test_suite" "parent" {
  project_id = data.betterado_project.test.id
  plan_id    = betterado_test_plan.suite_parent.id
  suite_id   = betterado_test_suite.test.id

  depends_on = [betterado_test_suite.child]
}
`, name)
}

// captureTestSuiteDataEvidence GETs the suite behind the data source and
// persists the response as forge demo evidence.
func captureTestSuiteDataEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("captureTestSuiteDataEvidence: %s not in state", tfNode)
		}
		suiteIDStr := res.Primary.Attributes["suite_id"]
		suiteID, err := strconv.Atoi(suiteIDStr)
		if err != nil {
			return fmt.Errorf("captureTestSuiteDataEvidence: suite_id %q: %w", suiteIDStr, err)
		}
		planIDStr := res.Primary.Attributes["plan_id"]
		planID, err := strconv.Atoi(planIDStr)
		if err != nil {
			return fmt.Errorf("captureTestSuiteDataEvidence: plan_id %q: %w", planIDStr, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("captureTestSuiteDataEvidence: build client: %w", err)
		}
		suite, err := clients.TestPlanClient.GetTestSuiteById(context.Background(), testplan.GetTestSuiteByIdArgs{
			Project: &projectID,
			PlanId:  &planID,
			SuiteId: &suiteID,
		})
		if err != nil {
			return fmt.Errorf("captureTestSuiteDataEvidence: GetTestSuiteById(%d): %w", suiteID, err)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/testplan/plans/%s/suites/%s?api-version=7.1", orgURL, projectID, planIDStr, suiteIDStr)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test_suite", url, suite)
		return nil
	}
}
