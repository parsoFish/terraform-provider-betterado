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

const buildArtifactsRunVar = "build03_artifacts_run"

func hclBuildArtifactsDataSource(pipelineName string) string {
	return build03AccRunHCL(pipelineName, buildArtifactsRunVar) + `
data "betterado_build_artifacts" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = var.build03_artifacts_run
}
`
}

func hclBuildArtifactsDataSourceByName(pipelineName, name string) string {
	return build03AccRunHCL(pipelineName, buildArtifactsRunVar) + fmt.Sprintf(`
data "betterado_build_artifacts" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = var.build03_artifacts_run
  name       = %q
}
`, name)
}

// TestAccBuildArtifactsDataSource_basic reads the artifacts of a run of a pipeline the test creates
// (a pipeline that queues a run when created, on the fixture project's repository). That run
// publishes no artifact, so the list is empty and a lookup by name fails with the service's "not
// found"; the populated list is covered by unit tests against the mocked client, because the
// fixture repository's pipeline cannot be changed to publish one from here.
func TestAccBuildArtifactsDataSource_basic(t *testing.T) {
	build03AccFixtureEnabled(t)
	pipeline := testutils.GenerateResourceName()
	var run build03AccRun
	tf := "data.betterado_build_artifacts.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuild03AccPipelinesDestroyed,
		Steps: []resource.TestStep{
			{
				Config: build03AccRunHCL(pipeline, buildArtifactsRunVar),
				Check:  build03AccAwaitRun(t, buildArtifactsRunVar, &run),
			},
			{
				Config: hclBuildArtifactsDataSource(pipeline),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPtr(tf, "build_id", &run.BuildIDText),
					checkBuildArtifactsMatchAPI(tf, &run),
				),
			},
			{
				Config:             hclBuildArtifactsDataSource(pipeline),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config:      hclBuildArtifactsDataSourceByName(pipeline, "no-such-artifact"),
				ExpectError: regexp.MustCompile(`(?s)Build artifact not found.*no-such-artifact`),
			},
		},
	})
}

// checkBuildArtifactsMatchAPI compares the data source's artifact count with the API's own list.
func checkBuildArtifactsMatchAPI(tfNode string, run *build03AccRun) resource.TestCheckFunc {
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
			BuildId: converter.Int(run.BuildID),
		})
		if err != nil {
			return fmt.Errorf("reading the artifacts of build %d: %w", run.BuildID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-artifacts",
			fmt.Sprintf("%s/%s/_apis/build/builds/%d/artifacts?api-version=7.1", build03AccOrgURL(), SharedFixtureProjectName, run.BuildID), list)
		if want := fmt.Sprint(len(*list)); count != want {
			return fmt.Errorf("artifacts.# is %s, the API lists %s", count, want)
		}
		return nil
	}
}
