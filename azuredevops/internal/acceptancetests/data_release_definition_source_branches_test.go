//go:build (all || data_release_definition_source_branches) && !exclude_data_release_definition_source_branches

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasetracking"
)

// TestAccDataReleaseDefinitionSourceBranches_Basic reads the source branches of a release definition through
// data.betterado_release_definition_source_branches. Terraform cannot create a release, so the test creates
// a definition and a release through the SDK and removes them when the test ends. The release has no build
// artifact (the shared project holds no build to take a version from), so the service lists no source
// branch; the list is compared with the API's and a nonexistent definition is an error.
//
//  1. read: the data source lists what the API lists and reports its ID.
//  2. idempotency: a re-plan produces no diff.
//  3. error: a definition that does not exist is reported, not read as empty.
//  4. destroy: the data source leaves the definition in place.
func TestAccDataReleaseDefinitionSourceBranches_Basic(t *testing.T) {
	fixture := releaseTrackingAccSetup(t, false)
	tfDataNode := "data.betterado_release_definition_source_branches.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseTrackingAccCheckDefinitionKept(fixture),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseDefinitionSourceBranches(fixture.ProjectID, fixture.DefinitionID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "release_definition_id", strconv.Itoa(fixture.DefinitionID)),
					resource.TestCheckResourceAttr(tfDataNode, "id", fmt.Sprintf("release-definition-source-branches-%s-%d", fixture.ProjectID, fixture.DefinitionID)),
					resource.TestCheckResourceAttrSet(tfDataNode, "source_branches.#"),
					checkDataReleaseDefinitionSourceBranchesMatchAPI(tfDataNode, fixture),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseDefinitionSourceBranches(fixture.ProjectID, fixture.DefinitionID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config:      hclDataReleaseDefinitionSourceBranches(fixture.ProjectID, fixture.DefinitionID+1000000),
				ExpectError: releaseTrackingAccDoesNotExist,
			},
		},
	})
}

// checkDataReleaseDefinitionSourceBranchesMatchAPI compares the listing with the API's, and captures the API
// response as live evidence.
func checkDataReleaseDefinitionSourceBranchesMatchAPI(tfDataNode string, fixture releaseTrackingAccFixture) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := releaseTrackingAccAttribute(s, tfDataNode, "source_branches.#")
		if err != nil {
			return err
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		branches, err := clients.ReleaseTrackingClient.GetSourceBranches(context.Background(), releasetracking.GetSourceBranchesArgs{
			Project: &fixture.ProjectID, DefinitionID: &fixture.DefinitionID,
		})
		if err != nil {
			return err
		}
		if want := strconv.Itoa(len(branches)); got != want {
			return fmt.Errorf("source_branches.# = %q, the API lists %s", got, want)
		}
		for i, branch := range branches {
			if v, _ := releaseTrackingAccAttribute(s, tfDataNode, fmt.Sprintf("source_branches.%d", i)); v != branch {
				return fmt.Errorf("source_branches.%d = %q, the API says %q", i, v, branch)
			}
		}
		url := fmt.Sprintf("%s/%s/_apis/release/definitions/%d/sourcebranches?api-version=7.1", releaseTrackingAccVsrmURL(), fixture.ProjectID, fixture.DefinitionID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-definition-source-branches", url, branches)
		return nil
	}
}

func hclDataReleaseDefinitionSourceBranches(projectID string, definitionID int) string {
	return fmt.Sprintf(`
data "betterado_release_definition_source_branches" "test" {
  project_id            = %[1]q
  release_definition_id = %[2]d
}
`, projectID, definitionID)
}
