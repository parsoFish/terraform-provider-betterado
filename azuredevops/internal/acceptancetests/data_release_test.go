//go:build (all || data_release) && !exclude_data_release

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataRelease_Basic reads a release through data.betterado_release. Terraform cannot create a
// release, so the test creates one (a manual stage with a pending approval step) through the SDK and
// removes it with its definition when the test ends.
//
//  1. read: the data source reports what the API reports for the release, its definition and its stage.
//  2. idempotency: a re-plan produces no diff.
//  3. destroy: the data source leaves the release in place.
func TestAccDataRelease_Basic(t *testing.T) {
	fixture := releaseInstanceAccSetup(t, true)
	tfDataNode := "data.betterado_release.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseInstanceAccCheckReleaseKept(fixture),
		Steps: []resource.TestStep{
			{
				Config: hclDataRelease(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "release_id", strconv.Itoa(fixture.ReleaseID)),
					resource.TestCheckResourceAttr(tfDataNode, "name", fixture.ReleaseName),
					resource.TestCheckResourceAttr(tfDataNode, "description", releaseInstanceAccDescription),
					resource.TestCheckResourceAttr(tfDataNode, "status", "active"),
					resource.TestCheckResourceAttr(tfDataNode, "reason", "manual"),
					resource.TestCheckResourceAttr(tfDataNode, "keep_forever", "false"),
					resource.TestCheckResourceAttr(tfDataNode, "release_definition_id", strconv.Itoa(fixture.DefinitionID)),
					resource.TestCheckResourceAttr(tfDataNode, "release_definition_name", fixture.DefinitionName),
					resource.TestCheckResourceAttrSet(tfDataNode, "created_by"),
					resource.TestCheckResourceAttrSet(tfDataNode, "created_on"),
					resource.TestCheckResourceAttr(tfDataNode, "artifacts.#", "0"),
					resource.TestCheckResourceAttr(tfDataNode, "environments.#", "1"),
					resource.TestCheckResourceAttr(tfDataNode, "environments.0.id", strconv.Itoa(fixture.EnvironmentID)),
					resource.TestCheckResourceAttr(tfDataNode, "environments.0.name", releaseInstanceAccStageName),
					resource.TestCheckResourceAttr(tfDataNode, "environments.0.status", "inProgress"),
					resource.TestCheckResourceAttr(tfDataNode, "environments.0.pre_deploy_approval_step_ids.#", "1"),
					resource.TestCheckResourceAttr(tfDataNode, "environments.0.pre_deploy_approval_step_ids.0", strconv.Itoa(fixture.ApprovalStepID)),
					checkDataReleaseMatchesAPI(tfDataNode, fixture),
				),
			},
			// Idempotency.
			{
				Config:             hclDataRelease(fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkDataReleaseMatchesAPI compares the data source with the release as the API returns it, and
// captures the API response as live evidence.
func checkDataReleaseMatchesAPI(tfDataNode string, fixture releaseInstanceAccFixture) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[tfDataNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfDataNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		rel, err := clients.ReleaseClient.GetRelease(context.Background(), releaseapi.GetReleaseArgs{Project: &fixture.ProjectID, ReleaseId: &fixture.ReleaseID})
		if err != nil {
			return err
		}
		if rel == nil || rel.Status == nil || rel.CreatedOn == nil || rel.ReleaseDefinition == nil || rel.ReleaseDefinition.Path == nil {
			return fmt.Errorf("the API release lacks status, createdOn or the definition path: %+v", rel)
		}
		for attr, want := range map[string]string{
			"status":                  string(*rel.Status),
			"release_definition_path": *rel.ReleaseDefinition.Path,
			"created_on":              rel.CreatedOn.Time.Format("2006-01-02T15:04:05Z07:00"),
		} {
			if got := ds.Primary.Attributes[attr]; got != want {
				return fmt.Errorf("%s = %q, the API says %q", attr, got, want)
			}
		}
		url := fmt.Sprintf("%s/%s/_apis/release/releases/%d?api-version=7.1", releaseInstanceAccVsrmURL(), fixture.ProjectID, fixture.ReleaseID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release", url, rel)
		return nil
	}
}

func hclDataRelease(fixture releaseInstanceAccFixture) string {
	return fmt.Sprintf(`
data "betterado_release" "test" {
  project_id = %[1]q
  release_id = %[2]d
}
`, fixture.ProjectID, fixture.ReleaseID)
}
