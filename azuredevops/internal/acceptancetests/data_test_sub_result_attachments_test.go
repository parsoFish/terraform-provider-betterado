//go:build (all || data_test_sub_result_attachments) && !exclude_data_test_sub_result_attachments

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The data source reads attachments that a test runner uploaded: Terraform cannot create a
// run, a result, a sub result or an attachment, and the campaign's live rules allow no
// writes outside Terraform. The test therefore runs against a sub result the operator
// names, and skips without one.
const (
	testSubResultAttachmentsAccProjectEnv = "AZDO_TEST_SUBRESULT_PROJECT"
	testSubResultAttachmentsAccRunEnv     = "AZDO_TEST_SUBRESULT_RUN_ID"
	testSubResultAttachmentsAccResultEnv  = "AZDO_TEST_SUBRESULT_RESULT_ID"
	testSubResultAttachmentsAccSubEnv     = "AZDO_TEST_SUBRESULT_SUB_RESULT_ID"
)

// TestAccDataTestSubResultAttachments_basic reads the attachments of the named sub result
// and compares each with the service's own answer.
func TestAccDataTestSubResultAttachments_basic(t *testing.T) {
	project := os.Getenv(testSubResultAttachmentsAccProjectEnv)
	runID := os.Getenv(testSubResultAttachmentsAccRunEnv)
	resultID := os.Getenv(testSubResultAttachmentsAccResultEnv)
	subID := os.Getenv(testSubResultAttachmentsAccSubEnv)
	if project == "" || runID == "" || resultID == "" || subID == "" {
		t.Skip("needs a sub result with an attachment: " + testSubResultAttachmentsAccProjectEnv + ", " + testSubResultAttachmentsAccRunEnv +
			", " + testSubResultAttachmentsAccResultEnv + " and " + testSubResultAttachmentsAccSubEnv + " not all set")
	}
	node := "data.betterado_test_sub_result_attachments.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTestSubResultAttachmentsData(project, runID, resultID, subID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", fmt.Sprintf("%s/%s/%s/%s", project, runID, resultID, subID)),
					resource.TestCheckResourceAttrSet(node, "attachments.0.id"),
					resource.TestCheckResourceAttrSet(node, "attachments.0.file_name"),
					resource.TestCheckResourceAttrSet(node, "attachments.0.created_date"),
					testSubResultAttachmentsAccCheckLive(node, project, runID, resultID, subID),
				),
			},
			{Config: hclTestSubResultAttachmentsData(project, runID, resultID, subID), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func hclTestSubResultAttachmentsData(project, runID, resultID, subID string) string {
	return fmt.Sprintf(`
data "betterado_test_sub_result_attachments" "test" {
  project_id    = %[1]q
  run_id        = %[2]q
  result_id     = %[3]q
  sub_result_id = %[4]q
}
`, project, runID, resultID, subID)
}

func testSubResultAttachmentsAccCheckLive(node, project, runID, resultID, subID string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		run, err1 := strconv.Atoi(runID)
		result, err2 := strconv.Atoi(resultID)
		sub, err3 := strconv.Atoi(subID)
		if err1 != nil || err2 != nil || err3 != nil {
			return fmt.Errorf("the run, result and sub result ids must be numbers")
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		attachments, err := clients.TestClient.GetTestSubResultAttachments(context.Background(), test.GetTestSubResultAttachmentsArgs{
			Project: &project, RunId: &run, TestCaseResultId: &result, TestSubResultId: &sub,
		})
		if err != nil {
			return fmt.Errorf("GetTestSubResultAttachments: %w", err)
		}
		url := fmt.Sprintf("%s/%s/_apis/test/Runs/%s/Results/%s/Attachments?subResultId=%s&api-version=7.1-preview.1",
			os.Getenv("AZDO_ORG_SERVICE_URL"), project, runID, resultID, subID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-sub-result-attachments", url, attachments)

		if got, want := rs.Primary.Attributes["attachments.#"], strconv.Itoa(len(*attachments)); got != want {
			return fmt.Errorf("attachments.# = %s, the service lists %s", got, want)
		}
		for i, a := range *attachments {
			prefix := fmt.Sprintf("attachments.%d.", i)
			if a.Id != nil && rs.Primary.Attributes[prefix+"id"] != strconv.Itoa(*a.Id) {
				return fmt.Errorf("%sid = %s, want %d", prefix, rs.Primary.Attributes[prefix+"id"], *a.Id)
			}
			if a.FileName != nil && rs.Primary.Attributes[prefix+"file_name"] != *a.FileName {
				return fmt.Errorf("%sfile_name = %s, want %s", prefix, rs.Primary.Attributes[prefix+"file_name"], *a.FileName)
			}
		}
		return nil
	}
}
