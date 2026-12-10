//go:build (all || data_release_changes) && !exclude_data_release_changes

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasereads"
)

// TestAccDataReleaseChanges_Basic reads the changes of a release created for the test. The release has
// no artifact, so the service lists no change: the test proves the route, the arguments and the empty
// list (the mapping of a change is covered by the unit tests).
func TestAccDataReleaseChanges_Basic(t *testing.T) {
	rel := releaseReadsAccStartRelease(t)
	node := "data.betterado_release_changes.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseChanges(rel, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", fmt.Sprintf("%s/%d", rel.ProjectID, rel.ReleaseID)),
					resource.TestCheckResourceAttr(node, "release_id", fmt.Sprint(rel.ReleaseID)),
					resource.TestCheckResourceAttr(node, "changes.#", "0"),
					captureReleaseChangesEvidence(node, rel),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseChanges(rel, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: every optional argument is accepted by the service.
			{
				Config: hclDataReleaseChanges(rel, fmt.Sprintf(`
  base_release_id = %d
  top             = 5`, rel.ReleaseID)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "top", "5"),
					resource.TestCheckResourceAttr(node, "base_release_id", fmt.Sprint(rel.ReleaseID)),
					resource.TestCheckResourceAttr(node, "changes.#", "0"),
				),
			},
		},
	})
}

func hclDataReleaseChanges(rel releaseReadsAccRelease, extra string) string {
	return fmt.Sprintf(`
data "betterado_release_changes" "test" {
  project_id = %[1]q
  release_id = %[2]d
  %[3]s
}
`, rel.ProjectID, rel.ReleaseID, extra)
}

// captureReleaseChangesEvidence records the live API response the data source was read from.
func captureReleaseChangesEvidence(node string, rel releaseReadsAccRelease) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if _, ok := s.RootModule().Resources[node]; !ok {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort evidence
		}
		got, err := clients.ReleaseReadsClient.GetReleaseChanges(context.Background(), releasereads.GetReleaseChangesArgs{Project: &rel.ProjectID, ReleaseID: &rel.ReleaseID})
		if err != nil || got == nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/release/releases/%d/changes?api-version=7.1", releaseReadsAccReleaseHostURL(), rel.ProjectID, rel.ReleaseID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-changes", url, *got)
		return nil
	}
}
