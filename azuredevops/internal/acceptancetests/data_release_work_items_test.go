//go:build (all || data_release_work_items) && !exclude_data_release_work_items

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseworkitems"
)

// TestAccDataReleaseWorkItems_Basic reads the work items of a release created through the SDK (Terraform
// cannot create one). The release has no build artifact, so the service links no work item to it: the
// test proves the route answers for the release and that the data source reports the empty list the
// service returns, then proves a second read with every optional argument set answers too.
func TestAccDataReleaseWorkItems_Basic(t *testing.T) {
	fixture := releaseInstanceFixture(t)
	tfDataNode := "data.betterado_release_work_items.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseWorkItems(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "release_id", fmt.Sprint(fixture.ReleaseID)),
					resource.TestCheckResourceAttrSet(tfDataNode, "id"),
					resource.TestCheckResourceAttr(tfDataNode, "work_items.#", "0"),
					releaseWorkItemsCaptureEvidence(fixture),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseWorkItems(fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Every optional argument set.
			{
				Config: hclDataReleaseWorkItemsWithOptions(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "top", "5"),
					resource.TestCheckResourceAttr(tfDataNode, "work_items.#", "0"),
				),
			},
		},
	})
}

// releaseWorkItemsCaptureEvidence records the API's answer for the release as live evidence.
func releaseWorkItemsCaptureEvidence(fixture releaseInstanceFixtureResult) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		refs, err := fixture.Clients.ReleaseWorkItemsClient.GetReleaseWorkItemsRefs(context.Background(), releaseworkitems.GetReleaseWorkItemsRefsArgs{
			Project:   converter.String(fixture.ProjectID),
			ReleaseId: converter.Int(fixture.ReleaseID),
		})
		if err != nil {
			return fmt.Errorf("reading the work items of release %d straight from the API: %w", fixture.ReleaseID, err)
		}
		if refs == nil {
			refs = []releaseapi.ReleaseWorkItemRef{}
		}
		url := fmt.Sprintf("%s/%s/_apis/release/releases/%d/workitems?api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), fixture.ProjectID, fixture.ReleaseID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-work-items", url, refs)
		return nil
	}
}

func hclDataReleaseWorkItems(fixture releaseInstanceFixtureResult) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

data "betterado_release_work_items" "test" {
  project_id = data.betterado_project.project.id
  release_id = %d
}
`, SharedFixtureProjectName, fixture.ReleaseID)
}

func hclDataReleaseWorkItemsWithOptions(fixture releaseInstanceFixtureResult) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

data "betterado_release_work_items" "test" {
  project_id      = data.betterado_project.project.id
  release_id      = %d
  base_release_id = %d
  top             = 5
  artifact_alias  = "_build"
}
`, SharedFixtureProjectName, fixture.ReleaseID, fixture.BaseReleaseID)
}
