//go:build (all || data_test_run) && !exclude_data_test_run

package acceptancetests

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// dataTestRunFixture is a test run created out of band: Terraform cannot create
// runs, only pipelines and test tooling do.
type dataTestRunFixture struct {
	runID    int
	planID   int
	runName  string
	planName string
}

// dataTestRunCreateFixture creates a test plan and a run in it (with one passed
// and two failed results) in the shared fixture project and removes both when
// the test ends. It is called only after the live gate, so it never runs in a
// plain `go test`.
func dataTestRunCreateFixture(t *testing.T, clients *client.AggregatedClient) dataTestRunFixture {
	t.Helper()
	project := SharedFixtureProjectName
	name := testutils.GenerateResourceName()
	fx := dataTestRunFixture{runName: name, planName: name + "-plan"}

	plan, err := clients.TestPlanClient.CreateTestPlan(clients.Ctx, testplan.CreateTestPlanArgs{
		Project:              &project,
		TestPlanCreateParams: &testplan.TestPlanCreateParams{Name: &fx.planName},
	})
	if err != nil || plan == nil || plan.Id == nil {
		t.Fatalf("create the fixture test plan: %v", err)
	}
	fx.planID = *plan.Id
	t.Cleanup(func() {
		if err := clients.TestPlanClient.DeleteTestPlan(clients.Ctx, testplan.DeleteTestPlanArgs{Project: &project, PlanId: &fx.planID}); err != nil {
			t.Errorf("delete the fixture test plan %d: %v", fx.planID, err)
		}
	})

	planRef := strconv.Itoa(fx.planID)
	run, err := clients.TestClient.CreateTestRun(clients.Ctx, test.CreateTestRunArgs{
		Project: &project,
		TestRun: &test.RunCreateModel{
			Name:       &fx.runName,
			Plan:       &test.ShallowReference{Id: &planRef},
			Automated:  converter.Bool(true),
			Comment:    converter.String("acceptance comment"),
			Controller: converter.String("acceptance-controller"),
			DueDate:    converter.String(time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)),
			Filter:     &test.RunFilter{SourceFilter: converter.String("*.test"), TestCaseFilter: converter.String("Category=acc")},
			State:      converter.String("InProgress"),
			Tags:       &[]test.TestTag{{Name: converter.String("acc-smoke")}},
		},
	})
	if err != nil || run == nil || run.Id == nil {
		t.Fatalf("create the fixture test run: %v", err)
	}
	fx.runID = *run.Id
	t.Cleanup(func() {
		if err := clients.TestClient.DeleteTestRun(clients.Ctx, test.DeleteTestRunArgs{Project: &project, RunId: &fx.runID}); err != nil {
			t.Errorf("delete the fixture test run %d: %v", fx.runID, err)
		}
	})

	now := azuredevops.Time{Time: time.Now().UTC()}
	result := func(title, outcome string) test.TestCaseResult {
		return test.TestCaseResult{
			TestCaseTitle:     converter.String(title),
			AutomatedTestName: converter.String(name + "." + title),
			Outcome:           converter.String(outcome),
			State:             converter.String("Completed"),
			StartedDate:       &now,
			CompletedDate:     &now,
		}
	}
	results := []test.TestCaseResult{result("passes", "Passed"), result("fails-one", "Failed"), result("fails-two", "Failed")}
	if _, err := clients.TestClient.AddTestResultsToTestRun(clients.Ctx, test.AddTestResultsToTestRunArgs{
		Project: &project, RunId: &fx.runID, Results: &results,
	}); err != nil {
		t.Fatalf("add results to the fixture test run: %v", err)
	}
	return fx
}

func TestAccDataTestRun_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	testutils.PreCheck(t, nil)
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("build the API client: %v", err)
	}
	fx := dataTestRunCreateFixture(t, clients)
	ds := "data.betterado_test_run.test"
	config := hclDataTestRunBasic(fx.runID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", strconv.Itoa(fx.runID)),
					resource.TestCheckResourceAttr(ds, "name", fx.runName),
					resource.TestCheckResourceAttr(ds, "comment", "acceptance comment"),
					resource.TestCheckResourceAttr(ds, "controller", "acceptance-controller"),
					resource.TestCheckResourceAttr(ds, "is_automated", "true"),
					resource.TestCheckResourceAttrSet(ds, "state"),
					resource.TestCheckResourceAttrSet(ds, "created_date"),
					resource.TestCheckResourceAttrSet(ds, "last_updated_date"),
					resource.TestCheckResourceAttrSet(ds, "due_date"),
					resource.TestCheckResourceAttrSet(ds, "revision"),
					resource.TestCheckResourceAttrSet(ds, "iteration"),
					resource.TestCheckResourceAttrSet(ds, "web_access_url"),
					resource.TestCheckResourceAttr(ds, "filter.source_filter", "*.test"),
					resource.TestCheckResourceAttr(ds, "filter.test_case_filter", "Category=acc"),
					resource.TestCheckResourceAttr(ds, "plan.id", strconv.Itoa(fx.planID)),
					resource.TestCheckResourceAttrPair(ds, "project.id", "data.betterado_project.test", "id"),
					resource.TestCheckResourceAttrSet(ds, "owner.id"),
					resource.TestCheckResourceAttrSet(ds, "last_updated_by.id"),
					resource.TestCheckResourceAttr(ds, "tags.#", "1"),
					resource.TestCheckResourceAttr(ds, "tags.0", "acc-smoke"),
					resource.TestCheckResourceAttr(ds, "total_tests", "3"),
					resource.TestCheckResourceAttr(ds, "passed_tests", "1"),
					resource.TestCheckResourceAttr(ds, "failed_tests", "2"),
					resource.TestCheckResourceAttrSet(ds, "run_statistics.#"),
					captureDataTestRunEvidence(ds),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func hclDataTestRunBasic(runID int) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

data "betterado_test_run" "test" {
  project_id = data.betterado_project.test.id
  run_id     = "%[1]d"
}
`, runID, SharedFixtureProjectName)
}

// captureDataTestRunEvidence stores the run the data source read, once, as live evidence.
func captureDataTestRunEvidence(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("captureDataTestRunEvidence: %s not found in state", dsNode)
		}
		projectID, runIDStr := res.Primary.Attributes["project_id"], res.Primary.Attributes["run_id"]
		runID, err := strconv.Atoi(runIDStr)
		if err != nil {
			return fmt.Errorf("captureDataTestRunEvidence: parse run id %q: %w", runIDStr, err)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("captureDataTestRunEvidence: build the API client: %w", err)
		}
		run, err := clients.TestClient.GetTestRunById(clients.Ctx, test.GetTestRunByIdArgs{Project: &projectID, RunId: &runID})
		if err != nil {
			return fmt.Errorf("captureDataTestRunEvidence: GetTestRunById(%d): %w", runID, err)
		}
		url := fmt.Sprintf("%s/%s/_apis/test/runs/%d?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, runID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-run", url, run)
		return nil
	}
}
