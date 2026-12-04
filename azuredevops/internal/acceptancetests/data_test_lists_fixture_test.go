//go:build all || data_test_runs || data_test_results || data_test_run_attachments || data_test_result_attachments || data_test_run_log_attachments || data_test_sessions

package acceptancetests

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Terraform cannot create test runs, results or attachments, so the acceptance
// tests of the test run list data sources create their fixtures through the SDK
// before the Terraform steps and delete the run (which removes its results and
// attachments) when the test ends.

const (
	testListFixtureWait     = 90 * time.Second
	testListFixtureInterval = 2 * time.Second
)

// testListFixtureSetup skips the test unless it is a live run, loads the
// credentials and returns a direct client plus the shared fixture project name.
func testListFixtureSetup(t *testing.T) (*client.AggregatedClient, string) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: TF_ACC not set")
	}
	testutils.PreCheck(t, nil)
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("build direct ADO client: %v", err)
	}
	return clients, SharedFixtureProjectName
}

// testListFixtureEventually polls check until it reports true, a hard error, or
// the wait expires. The service is eventually consistent after a write.
func testListFixtureEventually(t *testing.T, what string, check func() (bool, error)) {
	t.Helper()
	deadline := time.Now().Add(testListFixtureWait)
	for {
		ok, err := check()
		if err != nil {
			t.Fatalf("waiting for %s: %v", what, err)
		}
		if ok {
			return
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("timed out after %s waiting for %s", testListFixtureWait, what)
		}
		time.Sleep(testListFixtureInterval)
	}
}

// testListFixtureCreateRun creates an in-progress automated run named name in
// project, registers its deletion for the end of the test and returns its id.
func testListFixtureCreateRun(t *testing.T, clients *client.AggregatedClient, project, name string) int {
	t.Helper()
	run, err := clients.TestClient.CreateTestRun(context.Background(), test.CreateTestRunArgs{
		Project: &project,
		TestRun: &test.RunCreateModel{
			Name:      &name,
			Automated: converter.Bool(true),
			State:     converter.String("InProgress"),
		},
	})
	if err != nil {
		t.Fatalf("create test run %q: %v", name, err)
	}
	if run == nil || run.Id == nil {
		t.Fatalf("create test run %q: the service returned no run id", name)
	}
	runID := *run.Id
	t.Cleanup(func() { testListFixtureDeleteRun(t, clients, project, runID) })
	return runID
}

// testListFixtureDeleteRun deletes the fixture run and asserts it is gone.
func testListFixtureDeleteRun(t *testing.T, clients *client.AggregatedClient, project string, runID int) {
	t.Helper()
	if err := clients.TestClient.DeleteTestRun(context.Background(), test.DeleteTestRunArgs{Project: &project, RunId: &runID}); err != nil {
		t.Errorf("delete fixture test run %d: %v", runID, err)
		return
	}
	err := testutils.EventuallyGone(func() error {
		_, getErr := clients.TestClient.GetTestRunById(context.Background(), test.GetTestRunByIdArgs{Project: &project, RunId: &runID})
		if getErr == nil {
			return fmt.Errorf("test run %d still exists after delete", runID)
		}
		if msg := strings.ToLower(getErr.Error()); strings.Contains(msg, "404") || strings.Contains(msg, "not found") || strings.Contains(msg, "could not be found") {
			return nil
		}
		return getErr
	})
	if err != nil {
		t.Errorf("fixture test run %d: %v", runID, err)
	}
}

// testListFixtureWaitRunListed waits until the run shows up in the project's run list.
func testListFixtureWaitRunListed(t *testing.T, clients *client.AggregatedClient, project string, runID int) {
	t.Helper()
	testListFixtureEventually(t, fmt.Sprintf("test run %d in the run list", runID), func() (bool, error) {
		runs, err := clients.TestClient.GetTestRuns(context.Background(), test.GetTestRunsArgs{Project: &project, Top: converter.Int(1000)})
		if err != nil {
			return false, err
		}
		if runs == nil {
			return false, nil
		}
		for _, r := range *runs {
			if r.Id != nil && *r.Id == runID {
				return true, nil
			}
		}
		return false, nil
	})
}

// testListFixtureAddResult adds one result to the run and returns its id.
func testListFixtureAddResult(t *testing.T, clients *client.AggregatedClient, project string, runID int, title, outcome string) int {
	t.Helper()
	results, err := clients.TestClient.AddTestResultsToTestRun(context.Background(), test.AddTestResultsToTestRunArgs{
		Project: &project,
		RunId:   &runID,
		Results: &[]test.TestCaseResult{{
			TestCaseTitle:     &title,
			AutomatedTestName: converter.String("Fabrikam." + title),
			Outcome:           &outcome,
			State:             converter.String("Completed"),
		}},
	})
	if err != nil {
		t.Fatalf("add result %q to test run %d: %v", title, runID, err)
	}
	if results == nil || len(*results) != 1 || (*results)[0].Id == nil {
		t.Fatalf("add result %q to test run %d: the service returned no result id", title, runID)
	}
	return *(*results)[0].Id
}

// testListFixtureAttachmentModel builds an attachment request with the given
// file name, text content and comment.
func testListFixtureAttachmentModel(fileName, content, comment string) *test.TestAttachmentRequestModel {
	return &test.TestAttachmentRequestModel{
		AttachmentType: converter.String(string(test.AttachmentTypeValues.GeneralAttachment)),
		FileName:       &fileName,
		Comment:        &comment,
		Stream:         converter.String(base64.StdEncoding.EncodeToString([]byte(content))),
	}
}

// testListFixtureProjectConfig is the HCL block that resolves the shared fixture project.
func testListFixtureProjectConfig() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}
`, SharedFixtureProjectName)
}

// testListCheckIDSuffix asserts the `id` attribute of a list data source ends
// with suffix: the ids are `<project_id>/<run_id>...` and the project id is a
// generated GUID.
func testListCheckIDSuffix(node, suffix string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrWith(node, "id", func(value string) error {
		if !strings.HasSuffix(value, suffix) {
			return fmt.Errorf("id %q does not end with %q", value, suffix)
		}
		return nil
	})
}
