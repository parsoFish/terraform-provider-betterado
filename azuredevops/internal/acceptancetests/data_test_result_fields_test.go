//go:build (all || data_test_result) && !exclude_data_test_result

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	testResultAccFieldsPriority         = 1
	testResultAccFieldsStackTrace       = "at Betterado.Acc.Login() in Login.cs:line 42"
	testResultAccFieldsRevision         = 3
	testResultAccFieldsCaseTitleSuffix  = "-fields"
	testResultAccFieldsSubResultOutcome = "Failed"
)

// testResultAccFieldsAdd adds a second result to the fixture's run that sets the
// fields the plain fixture leaves at their defaults: priority, stack trace, the
// started date, the test case revision, the identity that ran the test and a rerun group with two
// sub results. It returns a copy of the fixture pointing at the new result.
func testResultAccFieldsAdd(t *testing.T, base *testResultAccFixture) *testResultAccFixture {
	t.Helper()
	c := base.clients
	f := *base
	f.title = base.title + testResultAccFieldsCaseTitleSuffix
	f.automatedName = base.automatedName + "Fields"

	started := azuredevops.Time{Time: time.Now().UTC().Add(-2 * time.Minute)}
	completed := azuredevops.Time{Time: time.Now().UTC().Add(-time.Minute)}
	group := test.ResultGroupTypeValues.Rerun
	subResults := []test.TestSubResult{
		{
			DisplayName: converter.String("attempt 1"), Outcome: converter.String(testResultAccFieldsSubResultOutcome),
			ErrorMessage: converter.String("first attempt failed"), SequenceId: converter.Int(1),
			StartedDate: &started, CompletedDate: &completed,
		},
		{
			DisplayName: converter.String("attempt 2"), Outcome: converter.String("Passed"),
			SequenceId: converter.Int(2), StartedDate: &started, CompletedDate: &completed,
		},
	}
	results, err := c.TestClient.AddTestResultsToTestRun(context.Background(), test.AddTestResultsToTestRunArgs{
		Project: &f.project,
		RunId:   &f.runID,
		Results: &[]test.TestCaseResult{{
			TestCaseTitle:        &f.title,
			AutomatedTestName:    &f.automatedName,
			AutomatedTestStorage: converter.String("betterado-acc-fields.dll"),
			AutomatedTestType:    converter.String("UnitTest"),
			Outcome:              converter.String("Failed"),
			State:                converter.String("Completed"),
			Priority:             converter.Int(testResultAccFieldsPriority),
			StackTrace:           converter.String(testResultAccFieldsStackTrace),
			StartedDate:          &started,
			CompletedDate:        &completed,
			Owner:                &webapi.IdentityRef{Id: &f.ownerID},
			TestCaseRevision:     converter.Int(testResultAccFieldsRevision),
			ResultGroupType:      &group,
			RunBy:                &webapi.IdentityRef{Id: &f.ownerID},
			SubResults:           &subResults,
		}},
	})
	if err != nil || results == nil || len(*results) != 1 || (*results)[0].Id == nil {
		t.Fatalf("adding the field-rich test result to run %d: %v", f.runID, err)
	}
	f.resultID = *(*results)[0].Id
	return &f
}

// TestAccTestResultDataSource_fields reads a result that carries a non-default
// value for the fields the plain fixture leaves empty, and compares every
// remaining attribute of the data source with the service's own answer. For an
// automated result the service returns no release, release reference, reset
// count, resolution state, test plan, test point or test suite: those read back as
// absent, equal to the service (a manual result taken from a test point carries
// them, and the Test Plans API answers "not authorized" for this account).
func TestAccTestResultDataSource_fields(t *testing.T) {
	fixture := testResultAccFieldsAdd(t, newTestResultAccFixture(t, 0))
	tf := "data.betterado_test_result.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTestResultDataSource(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "result_id", strconv.Itoa(fixture.resultID)),
					resource.TestCheckResourceAttr(tf, "priority", strconv.Itoa(testResultAccFieldsPriority)),
					resource.TestCheckResourceAttr(tf, "stack_trace", testResultAccFieldsStackTrace),
					resource.TestCheckResourceAttr(tf, "state", "Completed"),
					resource.TestCheckResourceAttrSet(tf, "started_date"),
					resource.TestCheckResourceAttr(tf, "test_case_revision", strconv.Itoa(testResultAccFieldsRevision)),
					// The service assigns the test case reference id itself and ignores the one sent.
					resource.TestCheckResourceAttrSet(tf, "test_case_reference_id"),
					resource.TestCheckResourceAttr(tf, "project.id", fixture.projectID(t)),
					resource.TestCheckResourceAttr(tf, "test_run.id", strconv.Itoa(fixture.runID)),
					resource.TestCheckResourceAttrSet(tf, "revision"),
					resource.TestCheckResourceAttr(tf, "run_by.id", fixture.ownerID),
					resource.TestCheckResourceAttr(tf, "result_group_type", "rerun"),
					resource.TestCheckResourceAttr(tf, "test_case.name", fixture.title),
					resource.TestCheckResourceAttr(tf, "sub_results.#", "2"),
					resource.TestCheckResourceAttr(tf, "sub_results.0.display_name", "attempt 1"),
					resource.TestCheckResourceAttr(tf, "sub_results.0.outcome", testResultAccFieldsSubResultOutcome),
					resource.TestCheckResourceAttr(tf, "sub_results.0.error_message", "first attempt failed"),
					resource.TestCheckResourceAttr(tf, "sub_results.1.display_name", "attempt 2"),
					resource.TestCheckResourceAttr(tf, "sub_results.1.outcome", "Passed"),
					testResultAccCheckFieldsAgainstService(tf, fixture),
				),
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

// projectID returns the id of the shared fixture project as the service reports it
// on a result of the fixture.
func (f *testResultAccFixture) projectID(t *testing.T) string {
	t.Helper()
	details := testResultAccDetails
	got, err := f.clients.TestClient.GetTestResultById(context.Background(), test.GetTestResultByIdArgs{
		Project: &f.project, RunId: &f.runID, TestCaseResultId: &f.resultID, DetailsToInclude: &details,
	})
	if err != nil || got == nil || got.Project == nil || got.Project.Id == nil {
		t.Fatalf("reading the project of result %d: %v", f.resultID, err)
	}
	return *got.Project.Id
}

// testResultAccFlattenSubResults lists a sub result tree depth first, the order the
// data source reports it in.
func testResultAccFlattenSubResults(in *[]test.TestSubResult) []test.TestSubResult {
	var out []test.TestSubResult
	if in == nil {
		return out
	}
	for _, s := range *in {
		out = append(out, s)
		out = append(out, testResultAccFlattenSubResults(s.SubResults)...)
	}
	return out
}

// testResultAccCheckFieldsAgainstService compares the attributes the data source
// gained for a full test result with a read of the same result from the service.
func testResultAccCheckFieldsAgainstService(tf string, fixture *testResultAccFixture) resource.TestCheckFunc {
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

		scalar("priority", intValue(got.Priority))
		scalar("reset_count", intValue(got.ResetCount))
		scalar("resolution_state", got.ResolutionState)
		scalar("resolution_state_id", intValue(got.ResolutionStateId))
		scalar("revision", intValue(got.Revision))
		scalar("stack_trace", got.StackTrace)
		scalar("started_date", timeValue(got.StartedDate))
		scalar("state", got.State)
		scalar("test_case_reference_id", intValue(got.TestCaseReferenceId))
		scalar("test_case_revision", intValue(got.TestCaseRevision))
		var group *string
		if got.ResultGroupType != nil {
			g := string(*got.ResultGroupType)
			group = &g
		}
		scalar("result_group_type", group)
		ref("project", got.Project)
		ref("release", got.Release)
		ref("test_case", got.TestCase)
		ref("test_plan", got.TestPlan)
		ref("test_point", got.TestPoint)
		ref("test_run", got.TestRun)
		ref("test_suite", got.TestSuite)
		if got.RunBy == nil {
			scalar("run_by.id", nil)
		} else {
			scalar("run_by.id", got.RunBy.Id)
			scalar("run_by.display_name", got.RunBy.DisplayName)
			scalar("run_by.unique_name", got.RunBy.UniqueName)
		}
		if got.ReleaseReference == nil {
			scalar("release_reference.id", nil)
		} else {
			scalar("release_reference.id", intValue(got.ReleaseReference.Id))
			scalar("release_reference.name", got.ReleaseReference.Name)
		}

		subs := testResultAccFlattenSubResults(got.SubResults)
		if have := attrs["sub_results.#"]; have != strconv.Itoa(len(subs)) {
			problems = append(problems, fmt.Sprintf("sub_results.# = %q, the service holds %d", have, len(subs)))
		}
		for i, sub := range subs {
			prefix := fmt.Sprintf("sub_results.%d.", i)
			scalar(prefix+"id", intValue(sub.Id))
			scalar(prefix+"parent_id", intValue(sub.ParentId))
			scalar(prefix+"sequence_id", intValue(sub.SequenceId))
			scalar(prefix+"display_name", sub.DisplayName)
			scalar(prefix+"outcome", sub.Outcome)
			scalar(prefix+"error_message", sub.ErrorMessage)
		}

		_ = testutils.CaptureLiveEvidence("acceptance-data-test-result-fields",
			fmt.Sprintf("GET {project}/_apis/test/Runs/%d/Results/%d?detailsToInclude=%s", fixture.runID, fixture.resultID, testResultAccDetails), got)
		if len(problems) > 0 {
			return fmt.Errorf("state differs from the service:\n  %s", strings.Join(problems, "\n  "))
		}
		return nil
	}
}
