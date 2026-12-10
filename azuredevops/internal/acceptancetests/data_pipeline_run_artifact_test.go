//go:build (all || data_pipeline_run_artifact) && !exclude_data_pipeline_run_artifact

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const pipelineRunArtifactNode = "data.betterado_pipeline_run_artifact.test"

// TestAccDataPipelineRunArtifact_basic queues a run of a pipeline that publishes an artifact, waits for it to
// succeed, and reads the artifact with the data source, comparing it with what the service reports.
func TestAccDataPipelineRunArtifact_basic(t *testing.T) {
	pipelineRunFixtureTest(t, true,
		func(pipelineID, runID, _ string) string {
			return fmt.Sprintf(`
data "betterado_pipeline_run_artifact" "test" {
  project_id    = data.betterado_project.test.id
  pipeline_id   = %[1]s
  run_id        = %[2]s
  artifact_name = %[3]q
}
`, pipelineID, runID, pipelineRunFixtureArtifactName)
		},
		func(fixture *pipelineRunFixture) resource.TestCheckFunc {
			return func(s *terraform.State) error {
				ds, ok := s.RootModule().Resources[pipelineRunArtifactNode]
				if !ok {
					return fmt.Errorf("%s is not in the state", pipelineRunArtifactNode)
				}
				attrs := ds.Primary.Attributes
				if attrs["name"] != pipelineRunFixtureArtifactName {
					return fmt.Errorf("the data source has artifact name %q, expected %q", attrs["name"], pipelineRunFixtureArtifactName)
				}
				clients, err := getDirectClient()
				if err != nil {
					return fmt.Errorf("building the direct client: %w", err)
				}
				name := pipelineRunFixtureArtifactName
				artifact, err := clients.PipelinesClient.GetArtifact(context.Background(), adoPipelines.GetArtifactArgs{
					Project: &fixture.projectID, PipelineId: &fixture.pipelineID, RunId: &fixture.runID, ArtifactName: &name,
				})
				if err != nil {
					return fmt.Errorf("reading artifact %q of run %d: %w", name, fixture.runID, err)
				}
				if artifact == nil || artifact.Name == nil || *artifact.Name != attrs["name"] {
					return fmt.Errorf("the data source has artifact %q, the service %v", attrs["name"], artifact)
				}
				orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
				url := fmt.Sprintf("%s/%s/_apis/pipelines/%d/runs/%d/artifacts?artifactName=%s&api-version=7.1-preview.1", orgURL, fixture.projectID, fixture.pipelineID, fixture.runID, name)
				_ = testutils.CaptureLiveEvidence("acceptance-data-pipeline_run_artifact", url, artifact)
				return nil
			}
		})
}
