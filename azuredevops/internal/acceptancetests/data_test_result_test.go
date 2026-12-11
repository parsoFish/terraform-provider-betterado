//go:build (all || data_test_result) && !exclude_data_test_result

package acceptancetests

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// testResultAccBuildEnv names the optional variable holding the id of a completed
// build in the shared fixture project. The service accepts a build reference on a
// test result only for a build it knows, and the project holds none by default.
const testResultAccBuildEnv = "AZDO_TEST_BUILD_ID"

// testResultAccDetails is the include list the data source sends: the check reads
// the result back from the service with the same list.
const testResultAccDetails = test.ResultDetails("iterations,workItems,subResults")

// testResultAccFixture is a test run with one result, created through the service
// for the test (the provider has no resource for either) and removed when the test
// ends together with the bug work item the result links.
type testResultAccFixture struct {
	clients         *client.AggregatedClient
	project         string
	runID           int
	resultID        int
	title           string
	automatedName   string
	bugID           string
	configurationID string
	ownerID         string
	buildID         int
}

func testResultAccIsNotFound(err error) bool {
	var wrapped azuredevops.WrappedError
	if errors.As(err, &wrapped) {
		return wrapped.StatusCode != nil && *wrapped.StatusCode == http.StatusNotFound
	}
	var wrappedPtr *azuredevops.WrappedError
	if errors.As(err, &wrappedPtr) {
		return wrappedPtr != nil && wrappedPtr.StatusCode != nil && *wrappedPtr.StatusCode == http.StatusNotFound
	}
	return false
}

// newTestResultAccFixture creates a run and a failed automated result in the shared
// fixture project and registers the cleanup of everything it created. A non-zero
// buildID makes the result reference that build.
func newTestResultAccFixture(t *testing.T, buildID int) *testResultAccFixture {
	t.Helper()
	testutils.PreCheck(t, nil)
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building the Azure DevOps client: %v", err)
	}
	f := &testResultAccFixture{clients: clients, project: SharedFixtureProjectName, buildID: buildID}
	name := testutils.GenerateResourceName()
	f.title = name + "-case"
	// The service keeps one title per automated test (name and storage): a second
	// result naming the same test is reported under the first one's title.
	f.automatedName = name + ".Login"

	f.createBug(t, name)
	f.discoverConfiguration(t)
	f.createRun(t, name)
	f.discoverOwner(t)
	f.addResult(t)
	return f
}

func (f *testResultAccFixture) createBug(t *testing.T, name string) {
	t.Helper()
	c := f.clients
	bug, err := c.WorkItemTrackingClient.CreateWorkItem(context.Background(), workitemtracking.CreateWorkItemArgs{
		Project: &f.project,
		Type:    converter.String("Bug"),
		Document: &[]webapi.JsonPatchOperation{{
			Op:    &webapi.OperationValues.Add,
			Path:  converter.String("/fields/System.Title"),
			Value: name + "-bug",
		}},
	})
	if err != nil || bug == nil || bug.Id == nil {
		t.Fatalf("creating the bug work item: %v", err)
	}
	bugID := *bug.Id
	f.bugID = strconv.Itoa(bugID)
	t.Cleanup(func() {
		// The SDK fails to decode the empty body of a permanent delete: the call has
		// still gone through, so the lookup below decides.
		_, delErr := c.WorkItemTrackingClient.DeleteWorkItem(context.Background(), workitemtracking.DeleteWorkItemArgs{
			Id: &bugID, Project: &f.project, Destroy: converter.Bool(true),
		})
		goneErr := testutils.EventuallyGone(func() error {
			_, err := c.WorkItemTrackingClient.GetWorkItem(context.Background(), workitemtracking.GetWorkItemArgs{Id: &bugID, Project: &f.project})
			if err == nil {
				return fmt.Errorf("bug work item %d still exists", bugID)
			}
			if testResultAccIsNotFound(err) {
				return nil
			}
			return fmt.Errorf("looking up bug work item %d: %w", bugID, err)
		})
		if goneErr != nil {
			t.Errorf("deleting bug work item %d (delete said: %v): %v", bugID, delErr, goneErr)
		}
	})
}

// discoverConfiguration picks the organisation's first test configuration, if any:
// the result links to it.
func (f *testResultAccFixture) discoverConfiguration(t *testing.T) {
	t.Helper()
	c := f.clients
	configs, err := c.TestPlanClient.GetTestConfigurations(context.Background(), testplan.GetTestConfigurationsArgs{Project: &f.project})
	if err != nil {
		t.Fatalf("listing test configurations: %v", err)
	}
	if configs != nil && len(configs.Value) > 0 && configs.Value[0].Id != nil {
		f.configurationID = strconv.Itoa(*configs.Value[0].Id)
	}
}

func (f *testResultAccFixture) createRun(t *testing.T, name string) {
	t.Helper()
	c := f.clients
	run, err := c.TestClient.CreateTestRun(context.Background(), test.CreateTestRunArgs{
		Project: &f.project,
		TestRun: &test.RunCreateModel{Name: &name, Automated: converter.Bool(true), State: converter.String("InProgress")},
	})
	if err != nil || run == nil || run.Id == nil {
		t.Fatalf("creating the test run: %v", err)
	}
	runID := *run.Id
	f.runID = runID
	t.Cleanup(func() {
		if err := c.TestClient.DeleteTestRun(context.Background(), test.DeleteTestRunArgs{Project: &f.project, RunId: &runID}); err != nil {
			t.Errorf("deleting test run %d: %v", runID, err)
			return
		}
		goneErr := testutils.EventuallyGone(func() error {
			_, err := c.TestClient.GetTestRunById(context.Background(), test.GetTestRunByIdArgs{Project: &f.project, RunId: &runID})
			if err == nil {
				return fmt.Errorf("test run %d still exists", runID)
			}
			if testResultAccIsNotFound(err) {
				return nil
			}
			return fmt.Errorf("looking up test run %d: %w", runID, err)
		})
		if goneErr != nil {
			t.Errorf("%v", goneErr)
		}
	})
}

// discoverOwner adds a throwaway result to the run and takes the identity the
// service records as its author: the real result names that identity as its owner.
func (f *testResultAccFixture) discoverOwner(t *testing.T) {
	t.Helper()
	c := f.clients
	title := f.title + "-seed"
	results, err := c.TestClient.AddTestResultsToTestRun(context.Background(), test.AddTestResultsToTestRunArgs{
		Project: &f.project,
		RunId:   &f.runID,
		Results: &[]test.TestCaseResult{{
			TestCaseTitle:     &title,
			AutomatedTestName: &title,
			Outcome:           converter.String("Passed"),
			State:             converter.String("Completed"),
		}},
	})
	if err != nil || results == nil || len(*results) != 1 {
		t.Fatalf("adding the seed result to run %d: %v", f.runID, err)
	}
	if (*results)[0].Id == nil {
		t.Fatalf("the service returned no id for the seed result")
	}
	// The add call answers with the new ids only: read the seed back.
	seed, err := c.TestClient.GetTestResultById(context.Background(), test.GetTestResultByIdArgs{
		Project: &f.project, RunId: &f.runID, TestCaseResultId: (*results)[0].Id,
	})
	if err != nil || seed == nil {
		t.Fatalf("reading the seed result back: %v", err)
	}
	if seed.LastUpdatedBy == nil || seed.LastUpdatedBy.Id == nil {
		t.Fatalf("the service did not report who wrote the seed result")
	}
	f.ownerID = *seed.LastUpdatedBy.Id
}

func (f *testResultAccFixture) addResult(t *testing.T) {
	t.Helper()
	c := f.clients
	started := azuredevops.Time{Time: time.Now().UTC().Add(-time.Minute)}
	completed := azuredevops.Time{Time: time.Now().UTC()}
	result := test.TestCaseResult{
		TestCaseTitle:        &f.title,
		AutomatedTestName:    &f.automatedName,
		AutomatedTestStorage: converter.String("betterado-acc.dll"),
		AutomatedTestType:    converter.String("UnitTest"),
		Outcome:              converter.String("Failed"),
		State:                converter.String("Completed"),
		ErrorMessage:         converter.String("assertion failed"),
		FailureType:          converter.String("Known Issue"),
		Comment:              converter.String("created by the acceptance test"),
		ComputerName:         converter.String("betterado-acc-agent"),
		StartedDate:          &started,
		CompletedDate:        &completed,
		Owner:                &webapi.IdentityRef{Id: &f.ownerID},
		AssociatedBugs:       &[]test.ShallowReference{{Id: &f.bugID}},
	}
	if f.configurationID != "" {
		result.Configuration = &test.ShallowReference{Id: &f.configurationID}
	}
	if f.buildID != 0 {
		result.Build = &test.ShallowReference{Id: converter.String(strconv.Itoa(f.buildID))}
		result.BuildReference = &test.BuildReference{Id: &f.buildID}
	}
	results, err := c.TestClient.AddTestResultsToTestRun(context.Background(), test.AddTestResultsToTestRunArgs{
		Project: &f.project,
		RunId:   &f.runID,
		Results: &[]test.TestCaseResult{result},
	})
	if err != nil || results == nil || len(*results) != 1 || (*results)[0].Id == nil {
		t.Fatalf("adding the test result to run %d: %v", f.runID, err)
	}
	f.resultID = *(*results)[0].Id
	f.waitResultShowsBug(t)
}

// testResultAccSettleTimeout bounds the wait for the service to show a new result's
// linked bug: the add call answers with the new id only, and the service has returned
// the result without its bugs for a few seconds after it, under load.
const testResultAccSettleTimeout = 2 * time.Minute

// waitResultShowsBug returns once two reads of the new result, with the include list the
// data source sends, show the bug the result links. The data source reads in a later
// step than this write and nothing it could settle on is in its own configuration, so
// the fixture, which made the write, is what waits.
func (f *testResultAccFixture) waitResultShowsBug(t *testing.T) {
	t.Helper()
	details := testResultAccDetails
	err := retry.UntilDiff(context.Background(), retry.Options{
		What:    fmt.Sprintf("test result %d of run %d to show its linked bug", f.resultID, f.runID),
		Timeout: testResultAccSettleTimeout,
		Stable:  2,
	}, func(ctx context.Context) (string, error) {
		got, err := f.clients.TestClient.GetTestResultById(ctx, test.GetTestResultByIdArgs{
			Project: &f.project, RunId: &f.runID, TestCaseResultId: &f.resultID, DetailsToInclude: &details,
		})
		if err != nil {
			return "", fmt.Errorf("reading test result %d of run %d: %w", f.resultID, f.runID, err)
		}
		if got != nil && got.AssociatedBugs != nil {
			for _, bug := range *got.AssociatedBugs {
				if bug.Id != nil && *bug.Id == f.bugID {
					return "", nil
				}
			}
		}
		return "associated bugs do not list bug " + f.bugID, nil
	})
	if err != nil {
		t.Fatalf("waiting for the service to show the new result: %v", err)
	}
}

// TestAccTestResultDataSource reads a test result created through the service and
// checks every attribute the data source reports against the service's own answer.
// Attributes the service does not return for an automated result (area, action
// recording, iteration details, build, failing since) must read back as absent.
func TestAccTestResultDataSource(t *testing.T) {
	fixture := newTestResultAccFixture(t, 0)
	tf := "data.betterado_test_result.test"

	checks := []resource.TestCheckFunc{
		resource.TestCheckResourceAttr(tf, "result_id", strconv.Itoa(fixture.resultID)),
		resource.TestCheckResourceAttr(tf, "test_case_title", fixture.title),
		resource.TestCheckResourceAttr(tf, "outcome", "Failed"),
		resource.TestCheckResourceAttr(tf, "error_message", "assertion failed"),
		resource.TestCheckResourceAttr(tf, "automated_test_name", fixture.automatedName),
		resource.TestCheckResourceAttr(tf, "automated_test_storage", "betterado-acc.dll"),
		resource.TestCheckResourceAttr(tf, "automated_test_type", "UnitTest"),
		resource.TestCheckResourceAttr(tf, "comment", "created by the acceptance test"),
		resource.TestCheckResourceAttr(tf, "computer_name", "betterado-acc-agent"),
		resource.TestCheckResourceAttrSet(tf, "completed_date"),
		resource.TestCheckResourceAttrSet(tf, "created_date"),
		resource.TestCheckResourceAttrSet(tf, "last_updated_date"),
		resource.TestCheckResourceAttrSet(tf, "last_updated_by.id"),
		resource.TestCheckResourceAttrSet(tf, "last_updated_by.display_name"),
		resource.TestCheckResourceAttr(tf, "owner.id", fixture.ownerID),
		resource.TestCheckResourceAttr(tf, "associated_bugs.#", "1"),
		resource.TestCheckResourceAttr(tf, "associated_bugs.0.id", fixture.bugID),
		resource.TestCheckResourceAttr(tf, "custom_fields.#", "0"),
		resource.TestCheckResourceAttr(tf, "iteration_details.#", "0"),
		resource.TestCheckNoResourceAttr(tf, "failing_since.date"),
		testResultAccCheckAgainstService(tf, fixture),
	}
	if fixture.configurationID != "" {
		checks = append(checks, resource.TestCheckResourceAttr(tf, "configuration.id", fixture.configurationID))
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTestResultDataSource(fixture),
				Check:  resource.ComposeTestCheckFunc(checks...),
			},
			// Idempotency: re-reading the data source must not plan a change.
			{
				Config:             hclTestResultDataSource(fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccTestResultDataSource_build reads a result that references a build. It needs
// the id of a completed build in the shared fixture project, which the project does
// not hold by default.
func TestAccTestResultDataSource_build(t *testing.T) {
	raw, ok := os.LookupEnv(testResultAccBuildEnv)
	if !ok || strings.TrimSpace(raw) == "" {
		t.Skipf("%s not set: needs a completed build in the shared fixture project", testResultAccBuildEnv)
	}
	buildID, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || buildID <= 0 {
		t.Fatalf("%s must be a build id: %q", testResultAccBuildEnv, raw)
	}
	fixture := newTestResultAccFixture(t, buildID)
	tf := "data.betterado_test_result.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTestResultDataSource(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "build.id", strconv.Itoa(buildID)),
					resource.TestCheckResourceAttr(tf, "build_reference.id", strconv.Itoa(buildID)),
					testResultAccCheckAgainstService(tf, fixture),
				),
			},
			{
				Config:             hclTestResultDataSource(fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// testResultAccCheckAgainstService compares the state with a read of the same result
// straight from the service: a field the service omits must be absent from the state.
func testResultAccCheckAgainstService(tf string, fixture *testResultAccFixture) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tf]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tf)
		}
		attrs := rs.Primary.Attributes
		details := testResultAccDetails
		got, err := fixture.clients.TestClient.GetTestResultById(context.Background(), test.GetTestResultByIdArgs{
			Project:          &fixture.project,
			RunId:            &fixture.runID,
			TestCaseResultId: &fixture.resultID,
			DetailsToInclude: &details,
		})
		if err != nil {
			return fmt.Errorf("reading test result %d of run %d from the service: %w", fixture.resultID, fixture.runID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-result",
			fmt.Sprintf("GET {project}/_apis/test/Runs/%d/Results/%d?detailsToInclude=%s", fixture.runID, fixture.resultID, testResultAccDetails), got)

		var problems []string
		scalar := func(attr string, want *string) {
			have, present := attrs[attr]
			switch {
			case want == nil && present:
				problems = append(problems, fmt.Sprintf("%s = %q, the service omits it", attr, have))
			case want != nil && (!present || have != *want):
				problems = append(problems, fmt.Sprintf("%s = %q, the service holds %q", attr, have, *want))
			}
		}
		timeValue := func(v *azuredevops.Time) *string {
			if v == nil || v.Time.IsZero() {
				return nil
			}
			s := v.Time.UTC().Format(time.RFC3339)
			return &s
		}
		intValue := func(v *int) *string {
			if v == nil {
				return nil
			}
			s := strconv.Itoa(*v)
			return &s
		}
		ref := func(attr string, r *test.ShallowReference) {
			if r == nil {
				scalar(attr+".id", nil)
				return
			}
			scalar(attr+".id", r.Id)
			scalar(attr+".name", r.Name)
		}
		identity := func(attr string, id *webapi.IdentityRef) {
			if id == nil {
				scalar(attr+".id", nil)
				return
			}
			scalar(attr+".id", id.Id)
			scalar(attr+".display_name", id.DisplayName)
			scalar(attr+".unique_name", id.UniqueName)
			scalar(attr+".descriptor", id.Descriptor)
		}

		scalar("afn_strip_id", intValue(got.AfnStripId))
		scalar("automated_test_id", got.AutomatedTestId)
		scalar("automated_test_name", got.AutomatedTestName)
		scalar("automated_test_storage", got.AutomatedTestStorage)
		scalar("automated_test_type", got.AutomatedTestType)
		scalar("automated_test_type_id", got.AutomatedTestTypeId)
		scalar("comment", got.Comment)
		scalar("completed_date", timeValue(got.CompletedDate))
		scalar("computer_name", got.ComputerName)
		scalar("created_date", timeValue(got.CreatedDate))
		scalar("last_updated_date", timeValue(got.LastUpdatedDate))
		ref("area", got.Area)
		ref("build", got.Build)
		ref("configuration", got.Configuration)
		identity("owner", got.Owner)
		identity("last_updated_by", got.LastUpdatedBy)
		if got.BuildReference == nil {
			scalar("build_reference.id", nil)
		} else {
			scalar("build_reference.id", intValue(got.BuildReference.Id))
			scalar("build_reference.number", got.BuildReference.Number)
		}
		if got.FailingSince == nil {
			scalar("failing_since.date", nil)
		} else {
			scalar("failing_since.date", timeValue(got.FailingSince.Date))
		}
		count := func(attr string, n int) {
			if have := attrs[attr+".#"]; have != strconv.Itoa(n) {
				problems = append(problems, fmt.Sprintf("%s.# = %q, the service holds %d", attr, have, n))
			}
		}
		bugs := 0
		if got.AssociatedBugs != nil {
			bugs = len(*got.AssociatedBugs)
			for i, bug := range *got.AssociatedBugs {
				scalar(fmt.Sprintf("associated_bugs.%d.id", i), bug.Id)
				scalar(fmt.Sprintf("associated_bugs.%d.name", i), bug.Name)
			}
		}
		count("associated_bugs", bugs)
		customFields, iterations := 0, 0
		if got.CustomFields != nil {
			customFields = len(*got.CustomFields)
		}
		if got.IterationDetails != nil {
			iterations = len(*got.IterationDetails)
		}
		count("custom_fields", customFields)
		count("iteration_details", iterations)

		if len(problems) > 0 {
			return fmt.Errorf("state differs from the service:\n  %s", strings.Join(problems, "\n  "))
		}
		return nil
	}
}

func hclTestResultDataSource(fixture *testResultAccFixture) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

data "betterado_test_result" "test" {
  project_id = data.betterado_project.project.id
  run_id     = %q
  result_id  = %q
}
`, SharedFixtureProjectName, strconv.Itoa(fixture.runID), strconv.Itoa(fixture.resultID))
}
