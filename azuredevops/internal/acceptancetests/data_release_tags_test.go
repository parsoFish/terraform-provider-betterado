//go:build (all || data_release_tags) && !exclude_data_release_tags

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseruntimereads"
)

// TestAccDataReleaseTags_Basic reads the tags of a release through data.betterado_release_tags. The
// test creates the release and tags it through the SDK host client and removes it with its definition
// when the test ends.
//
//  1. read: the data source reports the tags that were added, as the API reports them.
//  2. idempotency: a re-plan produces no diff.
//  3. destroy: the data source leaves the release in place.
func TestAccDataReleaseTags_Basic(t *testing.T) {
	tags := []string{"acc-canary", "acc-hotfix"}
	fixture := releaseRuntimeAccSetup(t, releaseRuntimeAccOptions{Tags: tags})
	tfDataNode := "data.betterado_release_tags.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseRuntimeAccCheckReleaseKept(fixture),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseTags(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "release_id", strconv.Itoa(fixture.ReleaseID)),
					resource.TestCheckResourceAttr(tfDataNode, "tags.#", strconv.Itoa(len(tags))),
					resource.TestCheckTypeSetElemAttr(tfDataNode, "tags.*", tags[0]),
					checkDataReleaseTagsMatchAPI(tfDataNode, fixture, tags),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseTags(fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkDataReleaseTagsMatchAPI compares the data source with the tags as the API returns them and
// captures the API response as live evidence.
func checkDataReleaseTagsMatchAPI(tfDataNode string, fixture releaseRuntimeAccFixture, want []string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[tfDataNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfDataNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		tags, err := clients.ReleaseRuntimeReadsClient.GetReleaseTags(context.Background(), releaseruntimereads.GetReleaseTagsArgs{Project: &fixture.ProjectID, ReleaseId: &fixture.ReleaseID})
		if err != nil {
			return err
		}
		if tags == nil || len(*tags) != len(want) {
			return fmt.Errorf("the API reports tags %v, the fixture added %v", tags, want)
		}
		for i, tag := range *tags {
			if got := ds.Primary.Attributes[fmt.Sprintf("tags.%d", i)]; got != tag {
				return fmt.Errorf("tags.%d = %q, the API says %q", i, got, tag)
			}
		}
		url := fmt.Sprintf("%s/%s/_apis/release/releases/%d/tags?api-version=7.1", releaseRuntimeAccVsrmURL(), fixture.ProjectID, fixture.ReleaseID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-tags", url, tags)
		return nil
	}
}

func hclDataReleaseTags(fixture releaseRuntimeAccFixture) string {
	return fmt.Sprintf(`
data "betterado_release_tags" "test" {
  project_id = %[1]q
  release_id = %[2]d
}
`, fixture.ProjectID, fixture.ReleaseID)
}
