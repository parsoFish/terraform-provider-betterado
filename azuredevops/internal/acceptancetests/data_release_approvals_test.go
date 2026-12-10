//go:build (all || data_release_approvals) && !exclude_data_release_approvals

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataReleaseApprovals_Basic creates a release that waits for a pre-deployment approval,
// then reads the approval queue filtered to that release: the pending approval reads back with its
// release, definition, stage and approver. An update step changes the status filter and the queue
// for the same release is empty.
func TestAccDataReleaseApprovals_Basic(t *testing.T) {
	rel := releaseReadsAccStartRelease(t)
	node := "data.betterado_release_approvals.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseApprovals(rel, `status_filter = "pending"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", rel.ProjectID),
					resource.TestCheckResourceAttr(node, "approvals.#", "1"),
					resource.TestCheckResourceAttrSet(node, "approvals.0.id"),
					resource.TestCheckResourceAttr(node, "approvals.0.status", "pending"),
					resource.TestCheckResourceAttr(node, "approvals.0.approval_type", "preDeploy"),
					resource.TestCheckResourceAttr(node, "approvals.0.approver_id", rel.ApproverID),
					resource.TestCheckResourceAttrSet(node, "approvals.0.approver_name"),
					resource.TestCheckResourceAttr(node, "approvals.0.is_automated", "false"),
					resource.TestCheckResourceAttr(node, "approvals.0.rank", "1"),
					resource.TestCheckResourceAttr(node, "approvals.0.release_id", fmt.Sprint(rel.ReleaseID)),
					resource.TestCheckResourceAttr(node, "approvals.0.release_name", rel.ReleaseName),
					resource.TestCheckResourceAttr(node, "approvals.0.release_definition_id", fmt.Sprint(rel.DefinitionID)),
					resource.TestCheckResourceAttr(node, "approvals.0.release_definition_name", rel.DefinitionName),
					resource.TestCheckResourceAttrSet(node, "approvals.0.release_environment_id"),
					resource.TestCheckResourceAttr(node, "approvals.0.release_environment_name", rel.StageName),
					resource.TestCheckResourceAttrSet(node, "approvals.0.created_on"),
					captureReleaseApprovalsEvidence(node, rel),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseApprovals(rel, `status_filter = "pending"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: a different filter changes the answer.
			{
				Config: hclDataReleaseApprovals(rel, `status_filter = "approved"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "status_filter", "approved"),
					resource.TestCheckResourceAttr(node, "approvals.#", "0"),
				),
			},
			// The type filter and the order are accepted together with the release filter.
			{
				Config: hclDataReleaseApprovals(rel, `
  type_filter = "preDeploy"
  query_order = "ascending"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "type_filter", "preDeploy"),
					resource.TestCheckResourceAttr(node, "approvals.#", "1"),
					resource.TestCheckResourceAttr(node, "approvals.0.release_id", fmt.Sprint(rel.ReleaseID)),
				),
			},
		},
	})
}

func hclDataReleaseApprovals(rel releaseReadsAccRelease, extra string) string {
	return fmt.Sprintf(`
data "betterado_release_approvals" "test" {
  project_id         = %[1]q
  release_ids_filter = [%[2]d]
  %[3]s
}
`, rel.ProjectID, rel.ReleaseID, extra)
}

// captureReleaseApprovalsEvidence records the live API response the data source was read from.
func captureReleaseApprovalsEvidence(node string, rel releaseReadsAccRelease) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if _, ok := s.RootModule().Resources[node]; !ok {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort evidence
		}
		got, err := clients.ReleaseClient.GetApprovals(context.Background(), releaseapi.GetApprovalsArgs{
			Project:          &rel.ProjectID,
			ReleaseIdsFilter: &[]int{rel.ReleaseID},
		})
		if err != nil || got == nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/release/approvals?releaseIdsFilter=%d&api-version=7.1", releaseReadsAccReleaseHostURL(), rel.ProjectID, rel.ReleaseID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-approvals", url, got.Value)
		return nil
	}
}
