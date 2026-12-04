//go:build (all || data_build_artifacts) && !exclude_data_build_artifacts

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func hclBuildArtifactsDataSource(buildID int) string {
	return build03AccProjectHCL() + fmt.Sprintf(`
data "betterado_build_artifacts" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = %d
}
`, buildID)
}

func hclBuildArtifactsDataSourceByName(buildID int, name string) string {
	return build03AccProjectHCL() + fmt.Sprintf(`
data "betterado_build_artifacts" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = %d
  name       = %q
}
`, buildID, name)
}

// TestAccBuildArtifactsDataSource_basic reads the artifacts of the fixture project's persistent
// run. That run published none, so the list is empty and a lookup by name fails with the
// service's "not found". A run that did publish artifacts needs a pipeline with a publish step
// and a hosted agent, which a test cannot queue through Terraform: the populated list is covered
// by unit tests against the mocked client only.
func TestAccBuildArtifactsDataSource_basic(t *testing.T) {
	run := build03AccFixtureRun(t)
	tf := "data.betterado_build_artifacts.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBuildArtifactsDataSource(run.BuildID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttr(tf, "build_id", fmt.Sprint(run.BuildID)),
					checkBuildArtifactsMatchAPI(tf, run.BuildID),
				),
			},
			{
				Config:      hclBuildArtifactsDataSourceByName(run.BuildID, "no-such-artifact"),
				ExpectError: regexp.MustCompile(`(?s)Build artifact not found.*no-such-artifact`),
			},
		},
	})
}

// checkBuildArtifactsMatchAPI compares the data source's artifact count with the API's own list.
func checkBuildArtifactsMatchAPI(tfNode string, buildID int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		count, err := build03AccAttr(s, tfNode, "artifacts.#")
		if err != nil {
			return err
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		list, err := clients.BuildClient.GetArtifacts(clients.Ctx, build.GetArtifactsArgs{
			Project: converter.String(SharedFixtureProjectName),
			BuildId: converter.Int(buildID),
		})
		if err != nil {
			return fmt.Errorf("reading the artifacts of build %d: %w", buildID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-artifacts",
			fmt.Sprintf("%s/%s/_apis/build/builds/%d/artifacts?api-version=7.1", build03AccOrgURL(), SharedFixtureProjectName, buildID), list)
		if want := fmt.Sprint(len(*list)); count != want {
			return fmt.Errorf("artifacts.# is %s, the API lists %s", count, want)
		}
		return nil
	}
}
