//go:build (all || data_release_approval_history) && !exclude_data_release_approval_history

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseinstancereads"
)

// TestAccDataReleaseApprovalHistory_Basic reads the approval history of a release approval step through
// data.betterado_release_approval_history. Terraform cannot create a release or start its stage, so the
// test creates a release with a manual stage through the SDK, starts the stage (the service then creates
// its pending pre-deployment approval step) and removes the release with its definition when the test
// ends. The service reports no history for a pending step, so the history list is empty; the mapping of
// history entries is covered by the unit tests.
//
//  1. read: the data source reports what the API reports for the approval step.
//  2. idempotency: a re-plan produces no diff.
//  3. destroy: the data source leaves the release in place.
func TestAccDataReleaseApprovalHistory_Basic(t *testing.T) {
	fixture := releaseInstanceAccSetup(t, true)
	tfDataNode := "data.betterado_release_approval_history.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseInstanceAccCheckReleaseKept(fixture),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseApprovalHistory(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "approval_step_id", strconv.Itoa(fixture.ApprovalStepID)),
					resource.TestCheckResourceAttr(tfDataNode, "id", fmt.Sprintf("release-approval-history-%s-%d", fixture.ProjectID, fixture.ApprovalStepID)),
					resource.TestCheckResourceAttrSet(tfDataNode, "status"),
					resource.TestCheckResourceAttrSet(tfDataNode, "history.#"),
					checkDataReleaseApprovalHistoryMatchesAPI(tfDataNode, fixture),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseApprovalHistory(fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkDataReleaseApprovalHistoryMatchesAPI compares the data source with the API's answer, and captures
// the API response as live evidence.
func checkDataReleaseApprovalHistoryMatchesAPI(tfDataNode string, fixture releaseInstanceAccFixture) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[tfDataNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfDataNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		approval, err := clients.ReleaseInstanceReadsClient.GetApprovalHistory(context.Background(), releaseinstancereads.GetApprovalHistoryArgs{
			Project: &fixture.ProjectID, ApprovalStepId: &fixture.ApprovalStepID,
		})
		if err != nil {
			return err
		}
		if approval == nil || approval.Status == nil {
			return fmt.Errorf("the API returned no approval record for step %d", fixture.ApprovalStepID)
		}
		if got := ds.Primary.Attributes["status"]; got != string(*approval.Status) {
			return fmt.Errorf("status = %q, the API says %q", got, *approval.Status)
		}
		wantHistory := 0
		if approval.History != nil {
			wantHistory = len(*approval.History)
		}
		if got := ds.Primary.Attributes["history.#"]; got != strconv.Itoa(wantHistory) {
			return fmt.Errorf("history.# = %q, the API lists %d", got, wantHistory)
		}
		url := fmt.Sprintf("%s/%s/_apis/release/approvals/%d/history?api-version=7.1", releaseInstanceAccVsrmURL(), fixture.ProjectID, fixture.ApprovalStepID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-approval-history", url, approval)
		return nil
	}
}

func hclDataReleaseApprovalHistory(fixture releaseInstanceAccFixture) string {
	return fmt.Sprintf(`
data "betterado_release_approval_history" "test" {
  project_id       = %[1]q
  approval_step_id = %[2]d
}
`, fixture.ProjectID, fixture.ApprovalStepID)
}
