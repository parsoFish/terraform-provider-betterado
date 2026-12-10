//go:build all || data_test_configurations || data_test_case_suites || data_test_cases || data_test_suites_recycle_bin

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
)

// dataTest08TestPlansWriteEnv names the opt-in variable for tests that need a test plan:
// creating one needs a Basic + Test Plans licence (or the test write scope) on the
// credential, which the shared campaign credential does not have.
const dataTest08TestPlansWriteEnv = "AZDO_TEST_TESTPLANS_WRITE"

func dataTest08SkipWithoutTestPlansWrite(t *testing.T) {
	t.Helper()
	if os.Getenv(dataTest08TestPlansWriteEnv) == "" {
		t.Skipf("Skip test due to %s not set (creating a test plan needs a Basic + Test Plans licence)", dataTest08TestPlansWriteEnv)
	}
}

// dataTest08OrgURL returns the organisation URL without a trailing slash.
func dataTest08OrgURL() string {
	return strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
}

// dataTest08ResourceInt reads the numeric id of a resource node from the state.
func dataTest08ResourceInt(s *terraform.State, node string) (int, error) {
	rs, ok := s.RootModule().Resources[node]
	if !ok {
		return 0, fmt.Errorf("resource %s not found in state", node)
	}
	return strconv.Atoi(rs.Primary.ID)
}

// dataTest08AddTestCaseToSuite adds a test case work item to a suite directly through
// the test plan API (the provider has no resource for suite membership yet).
func dataTest08AddTestCaseToSuite(t *testing.T, projectID string, planID, suiteID, testCaseID int) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("building the direct client: %v", err)
	}
	_, err = clients.TestPlanClient.AddTestCasesToSuite(context.Background(), testplan.AddTestCasesToSuiteArgs{
		Project: &projectID,
		PlanId:  &planID,
		SuiteId: &suiteID,
		SuiteTestCaseCreateUpdateParameters: &[]testplan.SuiteTestCaseCreateUpdateParameters{
			{WorkItem: &testplan.WorkItem{Id: &testCaseID}},
		},
	})
	if err != nil {
		t.Fatalf("adding test case %d to suite %d: %v", testCaseID, suiteID, err)
	}
}

// dataTest08SetupTestCase creates a Test Case work item in the shared fixture project and
// hands its id to the config as the Terraform variable varName (through TF_VAR_<varName>).
// betterado_workitem cannot destroy a Test Case ("use the Test Management REST API"), so the
// test creates it through the work item API and removes it through the Test Management API
// when the test ends. It returns the work item id.
func dataTest08SetupTestCase(t *testing.T, varName, title string) int {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("building the direct client: %v", err)
	}
	project := SharedFixtureProjectName
	workItemType := "Test Case"
	titlePath, titleOp := "/fields/System.Title", webapi.OperationValues.Add
	created, err := clients.WorkItemTrackingClient.CreateWorkItem(context.Background(), workitemtracking.CreateWorkItemArgs{
		Project:  &project,
		Type:     &workItemType,
		Document: &[]webapi.JsonPatchOperation{{Op: &titleOp, Path: &titlePath, Value: title}},
	})
	if err != nil {
		t.Fatalf("creating the test case work item: %v", err)
	}
	if created == nil || created.Id == nil {
		t.Fatalf("creating the test case work item returned no id")
	}
	id := *created.Id
	t.Cleanup(func() {
		if err := clients.TestPlanClient.DeleteTestCase(context.Background(), testplan.DeleteTestCaseArgs{Project: &project, TestCaseId: &id}); err != nil {
			t.Errorf("deleting test case %d (title %q): %v", id, title, err)
		}
	})

	envName := "TF_VAR_" + varName
	if err := os.Setenv(envName, strconv.Itoa(id)); err != nil {
		t.Fatalf("setting %s: %v", envName, err)
	}
	t.Cleanup(func() { _ = os.Unsetenv(envName) })
	return id
}
