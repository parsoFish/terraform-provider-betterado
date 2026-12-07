//go:build (all || data_test_runs) && !exclude_data_test_runs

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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccDataTestRuns_basic lists the runs of the shared project and checks a
// run created through the SDK is returned with its fields, then that the
// build_uri filter and top cap are applied by the service.
func TestAccDataTestRuns_basic(t *testing.T) {
	clients, project := testListFixtureSetup(t)
	runName := testutils.GenerateResourceName()
	runID := testListFixtureCreateRun(t, clients, project, runName)
	testListFixtureWaitRunListed(t, clients, project, runID)

	ds := "data.betterado_test_runs.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataTestRuns(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(ds, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckTypeSetElemNestedAttrs(ds, "runs.*", map[string]string{
						"id":           strconv.Itoa(runID),
						"name":         runName,
						"state":        "InProgress",
						"is_automated": "true",
					}),
					captureTestRunsEvidence(ds),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{Config: hclDataTestRuns(""), PlanOnly: true, ExpectNonEmptyPlan: false},
			// A build URI no run used filters every run out.
			{
				Config: hclDataTestRuns(`build_uri = "vstfs:///Build/Build/2147483000"`),
				Check:  resource.TestCheckResourceAttr(ds, "runs.#", "0"),
			},
			// top caps the listing.
			{
				Config: hclDataTestRuns(`top = 1`),
				Check:  resource.TestCheckResourceAttr(ds, "runs.#", "1"),
			},
		},
	})
}

func hclDataTestRuns(extra string) string {
	return testListFixtureProjectConfig() + fmt.Sprintf(`
data "betterado_test_runs" "test" {
  project_id = data.betterado_project.project.id
  %s
}
`, extra)
}

func captureTestRunsEvidence(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("captureTestRunsEvidence: %s not found in state", dsNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("captureTestRunsEvidence: get direct client: %w", err)
		}
		runs, err := clients.TestClient.GetTestRuns(context.Background(), test.GetTestRunsArgs{Project: &projectID, Top: converter.Int(5)})
		if err != nil {
			return fmt.Errorf("captureTestRunsEvidence: GetTestRuns: %w", err)
		}
		url := fmt.Sprintf("%s/%s/_apis/test/runs?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-runs", url, runs)
		return nil
	}
}
