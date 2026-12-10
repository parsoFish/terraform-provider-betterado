//go:build (all || data_test_run) && !exclude_data_test_run

package acceptancetests

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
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
	buildID  int // zero when the fixture project holds no build
	runName  string
	planName string
}

// dataTestRunCreateFixture creates a test run (with one passed and two failed
// results), linked to a new test plan when the identity may create one, in the
// shared fixture project and removes both when the test ends.
func dataTestRunCreateFixture(t *testing.T, clients *client.AggregatedClient) dataTestRunFixture {
	t.Helper()
	project := SharedFixtureProjectName
	name := testutils.GenerateResourceName()
	fx := dataTestRunFixture{runName: name, planName: name + "-plan"}

	// Linking the run to a plan needs the Test Plans licence, which the
	// organisation's test identity does not hold: without it the run is created
	// unlinked and the plan reference is not asserted.
	planRef := dataTestRunCreatePlan(t, clients, &fx)

	// The run is attached to the project's newest build when it has one.
	build := dataTestRunFindBuild(t, clients, &fx)

	run, err := clients.TestClient.CreateTestRun(context.Background(), test.CreateTestRunArgs{
		Project: &project,
		TestRun: &test.RunCreateModel{
			Build:      build,
			Name:       &fx.runName,
			Plan:       planRef,
			Automated:  converter.Bool(true),
			Comment:    converter.String("acceptance comment"),
			Controller: converter.String("acceptance-controller"),
			DueDate:    converter.String(time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)),
			State:      converter.String("InProgress"),
		},
	})
	if err != nil || run == nil || run.Id == nil {
		t.Fatalf("create the fixture test run: %v", err)
	}
	fx.runID = *run.Id
	t.Cleanup(func() {
		if err := clients.TestClient.DeleteTestRun(context.Background(), test.DeleteTestRunArgs{Project: &project, RunId: &fx.runID}); err != nil {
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
	if _, err := clients.TestClient.AddTestResultsToTestRun(context.Background(), test.AddTestResultsToTestRunArgs{
		Project: &project, RunId: &fx.runID, Results: &results,
	}); err != nil {
		t.Fatalf("add results to the fixture test run: %v", err)
	}

	// A completed run reports its passed and incomplete counts.
	if _, err := clients.TestClient.UpdateTestRun(context.Background(), test.UpdateTestRunArgs{
		Project: &project, RunId: &fx.runID, RunUpdateModel: &test.RunUpdateModel{
			State:             converter.String("Completed"),
			ErrorMessage:      converter.String("acceptance error"),
			BuildDropLocation: converter.String("drop/acceptance"),
		},
	}); err != nil {
		t.Fatalf("complete the fixture test run: %v", err)
	}
	return fx
}

// dataTestRunFindBuild returns a reference to the newest build of the fixture
// project, or nil when it holds none.
func dataTestRunFindBuild(t *testing.T, clients *client.AggregatedClient, fx *dataTestRunFixture) *test.ShallowReference {
	t.Helper()
	project := SharedFixtureProjectName
	builds, err := clients.BuildClient.GetBuilds(context.Background(), build.GetBuildsArgs{Project: &project, Top: converter.Int(1)})
	if err != nil {
		t.Fatalf("list the builds of the fixture project: %v", err)
	}
	if builds == nil || len(builds.Value) == 0 || builds.Value[0].Id == nil {
		t.Log("the fixture project holds no build: the run is created without one")
		return nil
	}
	fx.buildID = *builds.Value[0].Id
	return &test.ShallowReference{Id: converter.String(strconv.Itoa(fx.buildID))}
}

// dataTestRunCreatePlan creates the plan the run is linked to and registers its
// removal. It returns nil, leaving fx.planID zero, when the identity is not
// authorised to use test plans; any other failure ends the test.
func dataTestRunCreatePlan(t *testing.T, clients *client.AggregatedClient, fx *dataTestRunFixture) *test.ShallowReference {
	t.Helper()
	project := SharedFixtureProjectName
	plan, err := clients.TestPlanClient.CreateTestPlan(context.Background(), testplan.CreateTestPlanArgs{
		Project:              &project,
		TestPlanCreateParams: &testplan.TestPlanCreateParams{Name: &fx.planName},
	})
	if err != nil {
		var wrapped azuredevops.WrappedError
		if errors.As(err, &wrapped) && wrapped.StatusCode != nil && (*wrapped.StatusCode == 401 || *wrapped.StatusCode == 403) {
			t.Logf("test plans are not available to this identity (%v): the run is created without a plan", err)
			return nil
		}
		t.Fatalf("create the fixture test plan: %v", err)
	}
	if plan == nil || plan.Id == nil {
		t.Fatalf("create the fixture test plan: no plan returned")
	}
	fx.planID = *plan.Id
	t.Cleanup(func() {
		if err := clients.TestPlanClient.DeleteTestPlan(context.Background(), testplan.DeleteTestPlanArgs{Project: &project, PlanId: &fx.planID}); err != nil {
			t.Errorf("delete the fixture test plan %d: %v", fx.planID, err)
		}
	})
	return &test.ShallowReference{Id: converter.String(strconv.Itoa(fx.planID))}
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
	checks := dataTestRunChecks(ds, fx)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.ComposeTestCheckFunc(checks...),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// dataTestRunChecks asserts every field the fixture run sets, read back through the data source.
func dataTestRunChecks(ds string, fx dataTestRunFixture) []resource.TestCheckFunc {
	checks := []resource.TestCheckFunc{
		captureDataTestRunEvidence(ds),
		resource.TestCheckResourceAttr(ds, "id", strconv.Itoa(fx.runID)),
		resource.TestCheckResourceAttr(ds, "name", fx.runName),
		resource.TestCheckResourceAttr(ds, "comment", "acceptance comment"),
		resource.TestCheckResourceAttr(ds, "controller", "acceptance-controller"),
		resource.TestCheckResourceAttr(ds, "error_message", "acceptance error"),
		resource.TestCheckResourceAttr(ds, "drop_location", "drop/acceptance"),
		resource.TestCheckResourceAttr(ds, "is_automated", "true"),
		resource.TestCheckResourceAttr(ds, "state", "Completed"),
		resource.TestCheckResourceAttrSet(ds, "completed_date"),
		resource.TestCheckResourceAttrSet(ds, "created_date"),
		resource.TestCheckResourceAttrSet(ds, "last_updated_date"),
		resource.TestCheckResourceAttrSet(ds, "due_date"),
		resource.TestCheckResourceAttrSet(ds, "revision"),
		resource.TestCheckResourceAttrSet(ds, "post_process_state"),
		resource.TestCheckResourceAttr(ds, "incomplete_tests", "0"),
		resource.TestCheckResourceAttr(ds, "not_applicable_tests", "0"),
		resource.TestCheckResourceAttrSet(ds, "unanalyzed_tests"),
		resource.TestCheckResourceAttr(ds, "project.name", SharedFixtureProjectName),
		resource.TestCheckResourceAttr(ds, "run_statistics.#", "2"),
		resource.TestCheckResourceAttrSet(ds, "web_access_url"),
		resource.TestCheckResourceAttrPair(ds, "project.id", "data.betterado_project.test", "id"),
		resource.TestCheckResourceAttrSet(ds, "owner.id"),
		resource.TestCheckResourceAttrSet(ds, "last_updated_by.id"),
		resource.TestCheckResourceAttr(ds, "total_tests", "3"),
		resource.TestCheckResourceAttr(ds, "passed_tests", "1"),
		resource.TestCheckResourceAttr(ds, "failed_tests", "2"),
	}
	if fx.buildID != 0 {
		checks = append(
			checks,
			resource.TestCheckResourceAttr(ds, "build.id", strconv.Itoa(fx.buildID)),
			resource.TestCheckResourceAttrSet(ds, "build.name"),
			resource.TestCheckResourceAttr(ds, "build_configuration.id", strconv.Itoa(fx.buildID)),
			resource.TestCheckResourceAttrSet(ds, "build_configuration.build_definition_id"),
			resource.TestCheckResourceAttrSet(ds, "build_configuration.number"),
			resource.TestCheckResourceAttrSet(ds, "build_configuration.uri"),
			resource.TestCheckResourceAttr(ds, "pipeline_reference.pipeline_id", strconv.Itoa(fx.buildID)),
		)
	}
	if fx.planID != 0 {
		checks = append(checks, resource.TestCheckResourceAttr(ds, "plan.id", strconv.Itoa(fx.planID)))
	}
	return checks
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
		run, err := clients.TestClient.GetTestRunById(context.Background(), test.GetTestRunByIdArgs{Project: &projectID, RunId: &runID})
		if err != nil {
			return fmt.Errorf("captureDataTestRunEvidence: GetTestRunById(%d): %w", runID, err)
		}
		url := fmt.Sprintf("%s/%s/_apis/test/runs/%d?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, runID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-run", url, run)
		return nil
	}
}
