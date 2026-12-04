//go:build (all || data_test_run_attachments) && !exclude_data_test_run_attachments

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

// TestAccDataTestRunAttachments_basic lists the attachments of a run that got
// one through the SDK and checks the metadata round-trips.
func TestAccDataTestRunAttachments_basic(t *testing.T) {
	clients, project := testListFixtureSetup(t)
	runID := testListFixtureCreateRun(t, clients, project, testutils.GenerateResourceName())
	fileName := testutils.GenerateResourceName() + ".txt"
	content := "run attachment content"
	ref, err := clients.TestClient.CreateTestRunAttachment(context.Background(), test.CreateTestRunAttachmentArgs{
		Project:                &project,
		RunId:                  &runID,
		AttachmentRequestModel: testListFixtureAttachmentModel(fileName, content, "run attachment comment"),
	})
	if err != nil || ref == nil || ref.Id == nil {
		t.Fatalf("create run attachment: ref=%v err=%v", ref, err)
	}
	testListFixtureEventually(t, "the run attachment in the attachment list", func() (bool, error) {
		list, listErr := clients.TestClient.GetTestRunAttachments(context.Background(), test.GetTestRunAttachmentsArgs{Project: &project, RunId: &runID})
		return listErr == nil && list != nil && len(*list) == 1, listErr
	})

	ds := "data.betterado_test_run_attachments.test"
	runIDStr := strconv.Itoa(runID)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataTestRunAttachments(runID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "project_id", "data.betterado_project.project", "id"),
					testListCheckIDSuffix(ds, "/"+runIDStr),
					resource.TestCheckResourceAttr(ds, "run_id", runIDStr),
					resource.TestCheckResourceAttr(ds, "attachments.#", "1"),
					resource.TestCheckResourceAttr(ds, "attachments.0.id", strconv.Itoa(*ref.Id)),
					resource.TestCheckResourceAttr(ds, "attachments.0.file_name", fileName),
					resource.TestCheckResourceAttr(ds, "attachments.0.size", strconv.Itoa(len(content))),
					resource.TestCheckResourceAttr(ds, "attachments.0.comment", "run attachment comment"),
					resource.TestCheckResourceAttr(ds, "attachments.0.attachment_type", "generalAttachment"),
					resource.TestCheckResourceAttrSet(ds, "attachments.0.created_date"),
					resource.TestCheckResourceAttrSet(ds, "attachments.0.url"),
					captureTestRunAttachmentsEvidence(ds),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{Config: hclDataTestRunAttachments(runID), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func hclDataTestRunAttachments(runID int) string {
	return testListFixtureProjectConfig() + fmt.Sprintf(`
data "betterado_test_run_attachments" "test" {
  project_id = data.betterado_project.project.id
  run_id     = %q
}
`, strconv.Itoa(runID))
}

func captureTestRunAttachmentsEvidence(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("captureTestRunAttachmentsEvidence: %s not found in state", dsNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		runID, err := strconv.Atoi(res.Primary.Attributes["run_id"])
		if err != nil {
			return fmt.Errorf("captureTestRunAttachmentsEvidence: parse run_id: %w", err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("captureTestRunAttachmentsEvidence: get direct client: %w", err)
		}
		list, err := clients.TestClient.GetTestRunAttachments(context.Background(), test.GetTestRunAttachmentsArgs{Project: &projectID, RunId: &runID})
		if err != nil {
			return fmt.Errorf("captureTestRunAttachmentsEvidence: GetTestRunAttachments: %w", err)
		}
		url := fmt.Sprintf("%s/%s/_apis/test/Runs/%d/attachments?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, runID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-run-attachments", url, list)
		return nil
	}
}
