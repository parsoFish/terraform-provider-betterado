//go:build (all || data_release_changes) && !exclude_data_release_changes

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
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
