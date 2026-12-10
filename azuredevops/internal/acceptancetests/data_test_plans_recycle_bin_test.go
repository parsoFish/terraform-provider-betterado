//go:build (all || data_test_plans_recycle_bin) && !exclude_data_test_plans_recycle_bin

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

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccTestPlansRecycleBinData_basic reads the test plan recycle bin of the shared
// fixture project and compares the entries with what the service returns.
func TestAccTestPlansRecycleBinData_basic(t *testing.T) {
	tfNode := "data.betterado_test_plans_recycle_bin.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTestPlansRecycleBinData(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "plans.#"),
					testPlansRecycleBinMatchesLive(tfNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{Config: hclTestPlansRecycleBinData(), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccTestPlansRecycleBinData_deletedPlan deletes a plan (by removing it from the
// configuration) and finds it in the recycle bin. It needs the Basic + Test Plans access
// level (AZDO_TEST_TESTPLAN_LICENCE=1).
func TestAccTestPlansRecycleBinData_deletedPlan(t *testing.T) {
	if os.Getenv("AZDO_TEST_TESTPLAN_LICENCE") == "" {
		t.Skip("creating a test plan needs the Basic + Test Plans access level; AZDO_TEST_TESTPLAN_LICENCE not set")
	}
	name := testutils.GenerateResourceName()
	tfNode := "data.betterado_test_plans_recycle_bin.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: hclTestPlansRecycleBinPlan(name)},
			// The plan is destroyed here; the bin is read in the step after, so the read
			// cannot run before the delete.
			{Config: hclTestPlansRecycleBinProject()},
			{
				Config: hclTestPlansRecycleBinProject() + hclTestPlansRecycleBinBlock(),
				Check: resource.ComposeTestCheckFunc(
					testPlansRecycleBinHasPlanNamed(tfNode, name),
					testPlansRecycleBinMatchesLive(tfNode),
				),
			},
		},
	})
}

// testPlansRecycleBinMatchesLive lists the deleted plans straight from the API and
// compares their ids, in order, with the data source.
func testPlansRecycleBinMatchesLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("testPlansRecycleBinMatchesLive: %s not in state", tfNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("testPlansRecycleBinMatchesLive: building the client: %w", err)
		}
		token := ""
		var liveIDs []string
		for {
			page, err := clients.TestPlanRecycleBinClient.ListDeletedTestPlans(context.Background(), projectID, token)
			if err != nil {
				return fmt.Errorf("testPlansRecycleBinMatchesLive: listing the recycle bin: %w", err)
			}
			for _, plan := range page.Plans {
				liveIDs = append(liveIDs, strconv.Itoa(*plan.Id))
			}
			if page.ContinuationToken == "" {
				break
			}
			token = page.ContinuationToken
		}
		url := fmt.Sprintf("%s/%s/_apis/testplan/recycleBin/TestPlan?api-version=7.2-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-plans-recycle-bin", url, map[string][]string{"ids": liveIDs})

		if got := res.Primary.Attributes["plans.#"]; got != strconv.Itoa(len(liveIDs)) {
			return fmt.Errorf("data source lists %s deleted plans, the service %d", got, len(liveIDs))
		}
		for i, id := range liveIDs {
			if got := res.Primary.Attributes[fmt.Sprintf("plans.%d.id", i)]; got != id {
				return fmt.Errorf("plans.%d.id is %s, the service says %s", i, got, id)
			}
		}
		return nil
	}
}

// testPlansRecycleBinHasPlanNamed asserts the bin lists a plan with the name.
func testPlansRecycleBinHasPlanNamed(tfNode, name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("testPlansRecycleBinHasPlanNamed: %s not in state", tfNode)
		}
		n, err := strconv.Atoi(res.Primary.Attributes["plans.#"])
		if err != nil {
			return fmt.Errorf("plans.# is %q", res.Primary.Attributes["plans.#"])
		}
		for i := 0; i < n; i++ {
			if res.Primary.Attributes[fmt.Sprintf("plans.%d.name", i)] == name {
				return nil
			}
		}
		return fmt.Errorf("the recycle bin's %d plans do not include %q", n, name)
	}
}

func hclTestPlansRecycleBinProject() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}
`, SharedFixtureProjectName)
}

func hclTestPlansRecycleBinBlock() string {
	return `
data "betterado_test_plans_recycle_bin" "test" {
  project_id = data.betterado_project.project.id
}
`
}

func hclTestPlansRecycleBinData() string {
	return hclTestPlansRecycleBinProject() + hclTestPlansRecycleBinBlock()
}

func hclTestPlansRecycleBinPlan(name string) string {
	return hclTestPlansRecycleBinProject() + fmt.Sprintf(`
resource "betterado_test_plan" "test" {
  project_id = data.betterado_project.project.id
  name       = %[1]q
}
`, name)
}
