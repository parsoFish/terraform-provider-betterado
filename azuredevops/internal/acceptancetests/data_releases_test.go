//go:build (all || data_releases) && !exclude_data_releases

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
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccDataReleases_Basic reads back two releases created through the SDK (Terraform cannot create
// one) by the release definition filter and asserts every field of the newest, then narrows the list
// by status, search text, id, order and a creation time, and by a status that matches none.
func TestAccDataReleases_Basic(t *testing.T) {
	fixture := releaseInstanceFixture(t)
	tfDataNode := "data.betterado_releases.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleases(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfDataNode, "id"),
					// Two releases of the definition, newest first.
					resource.TestCheckResourceAttr(tfDataNode, "releases.#", "2"),
					resource.TestCheckResourceAttr(tfDataNode, "releases.1.id", strconv.Itoa(fixture.BaseReleaseID)),
					resource.TestCheckResourceAttr(tfDataNode, "releases.0.id", strconv.Itoa(fixture.ReleaseID)),
					resource.TestCheckResourceAttr(tfDataNode, "releases.0.name", fixture.ReleaseName),
					resource.TestCheckResourceAttr(tfDataNode, "releases.0.status", "active"),
					resource.TestCheckResourceAttr(tfDataNode, "releases.0.reason", "manual"),
					resource.TestCheckResourceAttr(tfDataNode, "releases.0.description", fixture.Description),
					resource.TestCheckResourceAttr(tfDataNode, "releases.0.release_definition_id", strconv.Itoa(fixture.DefinitionID)),
					resource.TestCheckResourceAttr(tfDataNode, "releases.0.release_definition_name", fixture.DefinitionName),
					resource.TestCheckResourceAttr(tfDataNode, "releases.0.release_definition_path", `\`),
					resource.TestCheckResourceAttr(tfDataNode, "releases.0.keep_forever", "false"),
					resource.TestCheckResourceAttrSet(tfDataNode, "releases.0.created_on"),
					resource.TestCheckResourceAttrSet(tfDataNode, "releases.0.created_by"),
					resource.TestCheckResourceAttrSet(tfDataNode, "releases.0.modified_on"),
					releasesCaptureEvidence(fixture),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleases(fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Filters that match.
			{
				Config: hclDataReleasesFiltered(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "releases.#", "1"),
					resource.TestCheckResourceAttr(tfDataNode, "releases.0.id", strconv.Itoa(fixture.ReleaseID)),
				),
			},
			// A filter that does not match returns an empty list.
			{
				Config: hclDataReleasesNoMatch(fixture),
				Check:  resource.TestCheckResourceAttr(tfDataNode, "releases.#", "0"),
			},
		},
	})
}

// releasesCaptureEvidence records the API's answer for the release list as live evidence.
func releasesCaptureEvidence(fixture releaseInstanceFixtureResult) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		list, err := fixture.Clients.ReleaseClient.GetReleases(context.Background(), releaseapi.GetReleasesArgs{
			Project:      converter.String(fixture.ProjectID),
			DefinitionId: converter.Int(fixture.DefinitionID),
		})
		if err != nil {
			return fmt.Errorf("reading the releases of definition %d straight from the API: %w", fixture.DefinitionID, err)
		}
		if list == nil || len(list.Value) != 2 || list.Value[0].Id == nil || *list.Value[0].Id != fixture.ReleaseID {
			return fmt.Errorf("the API does not list release %d first of two for definition %d: %+v", fixture.ReleaseID, fixture.DefinitionID, list)
		}
		url := fmt.Sprintf("%s/%s/_apis/release/releases?definitionId=%d&api-version=7.1",
			strings.TrimRight(strings.Replace(os.Getenv("AZDO_ORG_SERVICE_URL"), "dev.azure.com", "vsrm.dev.azure.com", 1), "/"), fixture.ProjectID, fixture.DefinitionID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-releases", url, list.Value)
		return nil
	}
}

// hclDataReleases lists the releases of the fixture's definition.
func hclDataReleases(fixture releaseInstanceFixtureResult) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

data "betterado_releases" "test" {
  project_id    = data.betterado_project.project.id
  definition_id = %d
}
`, SharedFixtureProjectName, fixture.DefinitionID)
}

// hclDataReleasesFiltered applies every filter to the fixture's second release.
func hclDataReleasesFiltered(fixture releaseInstanceFixtureResult) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

data "betterado_releases" "test" {
  project_id        = data.betterado_project.project.id
  definition_id     = %d
  status            = "active"
  search_text       = %q
  release_id_filter = [%d]
  query_order       = "ascending"
  top               = 1
  min_created_time  = "2020-01-01T00:00:00Z"
}
`, SharedFixtureProjectName, fixture.DefinitionID, fixture.ReleaseName, fixture.ReleaseID)
}

// hclDataReleasesNoMatch filters by a status none of the fixture's releases has.
func hclDataReleasesNoMatch(fixture releaseInstanceFixtureResult) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

data "betterado_releases" "test" {
  project_id    = data.betterado_project.project.id
  definition_id = %d
  status        = "abandoned"
}
`, SharedFixtureProjectName, fixture.DefinitionID)
}
