//go:build (all || data_test_results) && !exclude_data_test_results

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataTestResults_basic lists the results of a run created through the
// SDK, then filters them by outcome and caps them with top.
func TestAccDataTestResults_basic(t *testing.T) {
	clients, project := testListFixtureSetup(t)
	runID := testListFixtureCreateRun(t, clients, project, testutils.GenerateResourceName())
	passedTitle := testutils.GenerateResourceName()
	failedTitle := testutils.GenerateResourceName()
	passedID := testListFixtureAddResult(t, clients, project, runID, passedTitle, "Passed")
	failedID := testListFixtureAddResult(t, clients, project, runID, failedTitle, "Failed")
	testListFixtureEventually(t, "both results in the result list", func() (bool, error) {
		results, err := clients.TestClient.GetTestResults(context.Background(), test.GetTestResultsArgs{Project: &project, RunId: &runID})
		if err != nil {
			return false, err
		}
		return results != nil && len(*results) == 2, nil
	})

	ds := "data.betterado_test_results.test"
	runIDStr := strconv.Itoa(runID)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataTestResults(runID, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "project_id", "data.betterado_project.project", "id"),
					testListCheckIDSuffix(ds, "/"+runIDStr),
					resource.TestCheckResourceAttr(ds, "run_id", runIDStr),
					resource.TestCheckResourceAttr(ds, "results.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(ds, "results.*", map[string]string{
						"id":                  strconv.Itoa(passedID),
						"test_case_title":     passedTitle,
						"automated_test_name": "Fabrikam." + passedTitle,
						"outcome":             "Passed",
						"state":               "Completed",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(ds, "results.*", map[string]string{
						"id":              strconv.Itoa(failedID),
						"test_case_title": failedTitle,
						"outcome":         "Failed",
					}),
					captureTestResultsEvidence(ds),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{Config: hclDataTestResults(runID, ""), PlanOnly: true, ExpectNonEmptyPlan: false},
			// The outcomes filter is applied by the service.
			{
				Config: hclDataTestResults(runID, `outcomes = ["failed"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "results.#", "1"),
					resource.TestCheckResourceAttr(ds, "results.0.test_case_title", failedTitle),
				),
			},
			// top caps the listing.
			{
				Config: hclDataTestResults(runID, `top = 1`),
				Check:  resource.TestCheckResourceAttr(ds, "results.#", "1"),
			},
		},
	})
}

func hclDataTestResults(runID int, extra string) string {
	return testListFixtureProjectConfig() + fmt.Sprintf(`
data "betterado_test_results" "test" {
  project_id = data.betterado_project.project.id
  run_id     = %q
  %s
}
`, strconv.Itoa(runID), extra)
}

func captureTestResultsEvidence(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("captureTestResultsEvidence: %s not found in state", dsNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		runID, err := strconv.Atoi(res.Primary.Attributes["run_id"])
		if err != nil {
			return fmt.Errorf("captureTestResultsEvidence: parse run_id: %w", err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("captureTestResultsEvidence: get direct client: %w", err)
		}
		results, err := clients.TestClient.GetTestResults(context.Background(), test.GetTestResultsArgs{Project: &projectID, RunId: &runID})
		if err != nil {
			return fmt.Errorf("captureTestResultsEvidence: GetTestResults: %w", err)
		}
		url := fmt.Sprintf("%s/%s/_apis/test/Runs/%d/results?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, runID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-results", url, results)
		return nil
	}
}
