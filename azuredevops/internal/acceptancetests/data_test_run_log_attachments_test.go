//go:build (all || data_test_run_log_attachments) && !exclude_data_test_run_log_attachments

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testresults"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataTestRunLogAttachments_basic lists the log-store attachments of a
// run that got one through the SDK and checks the metadata round-trips.
func TestAccDataTestRunLogAttachments_basic(t *testing.T) {
	clients, project := testListFixtureSetup(t)
	runID := testListFixtureCreateRun(t, clients, project, testutils.GenerateResourceName())
	fileName := testutils.GenerateResourceName() + ".log"
	content := "run log content"
	if _, err := clients.TestResultsClient.CreateTestRunLogStoreAttachment(context.Background(), testresults.CreateTestRunLogStoreAttachmentArgs{
		Project:                &project,
		RunId:                  &runID,
		AttachmentRequestModel: testListFixtureAttachmentModel(fileName, content, "run log comment"),
	}); err != nil {
		t.Fatalf("create run log-store attachment: %v", err)
	}
	testListFixtureEventually(t, "the log-store attachment in the attachment list", func() (bool, error) {
		list, listErr := clients.TestResultsClient.GetTestRunLogStoreAttachments(context.Background(), testresults.GetTestRunLogStoreAttachmentsArgs{Project: &project, RunId: &runID})
		return listErr == nil && list != nil && len(*list) == 1, listErr
	})

	ds := "data.betterado_test_run_log_attachments.test"
	runIDStr := strconv.Itoa(runID)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataTestRunLogAttachments(runID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "project_id", "data.betterado_project.project", "id"),
					testListCheckIDSuffix(ds, "/"+runIDStr),
					resource.TestCheckResourceAttr(ds, "run_id", runIDStr),
					resource.TestCheckResourceAttr(ds, "attachments.#", "1"),
					resource.TestCheckResourceAttr(ds, "attachments.0.file_name", fileName),
					resource.TestCheckResourceAttr(ds, "attachments.0.size", strconv.Itoa(len(content))),
					resource.TestCheckResourceAttrSet(ds, "attachments.0.created_date"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{Config: hclDataTestRunLogAttachments(runID), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func hclDataTestRunLogAttachments(runID int) string {
	return testListFixtureProjectConfig() + fmt.Sprintf(`
data "betterado_test_run_log_attachments" "test" {
  project_id = data.betterado_project.project.id
  run_id     = %q
}
`, strconv.Itoa(runID))
}
