//go:build (all || data_test_result_attachments) && !exclude_data_test_result_attachments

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

// TestAccDataTestResultAttachments_basic lists the attachments of a test result
// that got one through the SDK and checks the metadata round-trips.
func TestAccDataTestResultAttachments_basic(t *testing.T) {
	clients, project := testListFixtureSetup(t)
	runID := testListFixtureCreateRun(t, clients, project, testutils.GenerateResourceName())
	resultID := testListFixtureAddResult(t, clients, project, runID, testutils.GenerateResourceName(), "Passed")
	fileName := testutils.GenerateResourceName() + ".txt"
	content := "result attachment content"
	ref, err := clients.TestClient.CreateTestResultAttachment(context.Background(), test.CreateTestResultAttachmentArgs{
		Project:                &project,
		RunId:                  &runID,
		TestCaseResultId:       &resultID,
		AttachmentRequestModel: testListFixtureAttachmentModel(fileName, content, "result attachment comment"),
	})
	if err != nil || ref == nil || ref.Id == nil {
		t.Fatalf("create result attachment: ref=%v err=%v", ref, err)
	}
	testListFixtureEventually(t, "the result attachment in the attachment list", func() (bool, error) {
		list, listErr := clients.TestClient.GetTestResultAttachments(context.Background(), test.GetTestResultAttachmentsArgs{Project: &project, RunId: &runID, TestCaseResultId: &resultID})
		return listErr == nil && list != nil && len(*list) == 1, listErr
	})

	ds := "data.betterado_test_result_attachments.test"
	idSuffix := fmt.Sprintf("/%d/%d", runID, resultID)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataTestResultAttachments(runID, resultID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "project_id", "data.betterado_project.project", "id"),
					testListCheckIDSuffix(ds, idSuffix),
					resource.TestCheckResourceAttr(ds, "run_id", strconv.Itoa(runID)),
					resource.TestCheckResourceAttr(ds, "result_id", strconv.Itoa(resultID)),
					resource.TestCheckResourceAttr(ds, "attachments.#", "1"),
					resource.TestCheckResourceAttr(ds, "attachments.0.id", strconv.Itoa(*ref.Id)),
					resource.TestCheckResourceAttr(ds, "attachments.0.file_name", fileName),
					resource.TestCheckResourceAttr(ds, "attachments.0.size", strconv.Itoa(len(content))),
					resource.TestCheckResourceAttr(ds, "attachments.0.comment", "result attachment comment"),
					resource.TestCheckResourceAttr(ds, "attachments.0.attachment_type", "generalAttachment"),
					resource.TestCheckResourceAttrSet(ds, "attachments.0.created_date"),
					resource.TestCheckResourceAttrSet(ds, "attachments.0.url"),
					captureTestResultAttachmentsEvidence(ds),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{Config: hclDataTestResultAttachments(runID, resultID), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func hclDataTestResultAttachments(runID, resultID int) string {
	return testListFixtureProjectConfig() + fmt.Sprintf(`
data "betterado_test_result_attachments" "test" {
  project_id = data.betterado_project.project.id
  run_id     = %q
  result_id  = %q
}
`, strconv.Itoa(runID), strconv.Itoa(resultID))
}

func captureTestResultAttachmentsEvidence(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("captureTestResultAttachmentsEvidence: %s not found in state", dsNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		runID, err := strconv.Atoi(res.Primary.Attributes["run_id"])
		if err != nil {
			return fmt.Errorf("captureTestResultAttachmentsEvidence: parse run_id: %w", err)
		}
		resultID, err := strconv.Atoi(res.Primary.Attributes["result_id"])
		if err != nil {
			return fmt.Errorf("captureTestResultAttachmentsEvidence: parse result_id: %w", err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("captureTestResultAttachmentsEvidence: get direct client: %w", err)
		}
		list, err := clients.TestClient.GetTestResultAttachments(context.Background(), test.GetTestResultAttachmentsArgs{Project: &projectID, RunId: &runID, TestCaseResultId: &resultID})
		if err != nil {
			return fmt.Errorf("captureTestResultAttachmentsEvidence: GetTestResultAttachments: %w", err)
		}
		url := fmt.Sprintf("%s/%s/_apis/test/Runs/%d/Results/%d/attachments?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, runID, resultID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-result-attachments", url, list)
		return nil
	}
}
