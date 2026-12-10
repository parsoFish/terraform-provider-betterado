//go:build (all || data_release_definition_tags) && !exclude_data_release_definition_tags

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

// TestAccDataReleaseDefinitionTags_Basic reads release definition tags through
// data.betterado_release_definition_tags. Terraform has no resource for a tag, so the test creates a release
// definition and tags it through the API; the definition (and with it the tag) is removed when the test ends.
//
//  1. project: the project's tag list holds the tag.
//  2. definition: the tags of the one definition are exactly the tag.
//  3. idempotency: a re-plan of step 2 produces no diff.
//  4. destroy: the data source leaves the definition in place.
func TestAccDataReleaseDefinitionTags_Basic(t *testing.T) {
	fixture := releaseTrackingAccSetup(t, false)
	tag := testutils.GenerateResourceName()
	releaseTrackingAccTagDefinition(t, fixture.ProjectID, fixture.DefinitionID, tag)
	tfDataNode := "data.betterado_release_definition_tags.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseTrackingAccCheckDefinitionKept(fixture),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseDefinitionTags(fixture.ProjectID, 0),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "id", fmt.Sprintf("release-definition-tags-%s", fixture.ProjectID)),
					resource.TestCheckNoResourceAttr(tfDataNode, "release_definition_id"),
					checkDataReleaseDefinitionTagsContain(tfDataNode, tag),
				),
			},
			{
				Config: hclDataReleaseDefinitionTags(fixture.ProjectID, fixture.DefinitionID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "release_definition_id", strconv.Itoa(fixture.DefinitionID)),
					resource.TestCheckResourceAttr(tfDataNode, "id", fmt.Sprintf("release-definition-tags-%s-%d", fixture.ProjectID, fixture.DefinitionID)),
					resource.TestCheckResourceAttr(tfDataNode, "tags.#", "1"),
					resource.TestCheckResourceAttr(tfDataNode, "tags.0", tag),
					checkDataReleaseDefinitionTagsMatchAPI(tfDataNode, fixture),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseDefinitionTags(fixture.ProjectID, fixture.DefinitionID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkDataReleaseDefinitionTagsContain asserts the listing holds the tag.
func checkDataReleaseDefinitionTagsContain(tfDataNode, tag string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfDataNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfDataNode)
		}
		count, err := strconv.Atoi(rs.Primary.Attributes["tags.#"])
		if err != nil {
			return fmt.Errorf("tags.# is not a number: %w", err)
		}
		for i := 0; i < count; i++ {
			if rs.Primary.Attributes[fmt.Sprintf("tags.%d", i)] == tag {
				return nil
			}
		}
		return fmt.Errorf("the project's tags (%d) do not hold %q", count, tag)
	}
}

// checkDataReleaseDefinitionTagsMatchAPI compares the listing with the API's, and captures the API response as
// live evidence.
func checkDataReleaseDefinitionTagsMatchAPI(tfDataNode string, fixture releaseTrackingAccFixture) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		tags, err := clients.ReleaseTrackingClient.GetDefinitionTags(context.Background(), releasetracking.GetDefinitionTagsArgs{
			Project: &fixture.ProjectID, DefinitionID: &fixture.DefinitionID,
		})
		if err != nil {
			return err
		}
		if got, want := mustReleaseTrackingAttr(s, tfDataNode, "tags.#"), strconv.Itoa(len(tags)); got != want {
			return fmt.Errorf("tags.# = %q, the API lists %s", got, want)
		}
		url := fmt.Sprintf("%s/%s/_apis/release/definitions/%d/tags?api-version=7.1", releaseTrackingAccVsrmURL(), fixture.ProjectID, fixture.DefinitionID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-definition-tags", url, tags)
		return nil
	}
}

// hclDataReleaseDefinitionTags lists the project's tags (definitionID 0) or those of one definition.
func hclDataReleaseDefinitionTags(projectID string, definitionID int) string {
	definition := "null"
	if definitionID != 0 {
		definition = strconv.Itoa(definitionID)
	}
	return fmt.Sprintf(`
data "betterado_release_definition_tags" "test" {
  project_id            = %[1]q
  release_definition_id = %[2]s
}
`, projectID, definition)
}
