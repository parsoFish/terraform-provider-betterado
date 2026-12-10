//go:build (all || data_pipeline) && !exclude_data_pipeline

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccDataPipeline_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfResNode := "betterado_pipeline.test"
	tfDataNode := "data.betterado_pipeline.test"
	tfByNameNode := "data.betterado_pipeline.by_name"
	tfAtVersionNode := "data.betterado_pipeline.at_version"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkPipelineDestroyed,
		Steps: []resource.TestStep{
			// Step 1: create resource + read back via data source; verify matching attrs.
			{
				Config: hclDataPipelineBasic(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfDataNode, "name", tfResNode, "name"),
					resource.TestCheckResourceAttrPair(tfDataNode, "folder", tfResNode, "folder"),
					resource.TestCheckResourceAttrPair(tfDataNode, "revision", tfResNode, "revision"),
					resource.TestCheckResourceAttrPair(tfDataNode, "url", tfResNode, "url"),
					resource.TestCheckResourceAttrPair(tfDataNode, "configuration_type", tfResNode, "configuration_type"),
					resource.TestCheckResourceAttrPair(tfDataNode, "configuration_path", tfResNode, "yaml_path"),
					resource.TestCheckResourceAttrPair(tfDataNode, "repository_id", tfResNode, "repo_id"),
					resource.TestCheckResourceAttrPair(tfDataNode, "repository_type", tfResNode, "repo_type"),
					resource.TestCheckResourceAttrPair(tfDataNode, "web_url", tfResNode, "web_url"),
					resource.TestCheckResourceAttrSet(tfDataNode, "id"),
					// Lookup by name (and folder) finds the same pipeline.
					resource.TestCheckResourceAttrPair(tfByNameNode, "pipeline_id", tfDataNode, "pipeline_id"),
					resource.TestCheckResourceAttrPair(tfByNameNode, "id", tfResNode, "id"),
					resource.TestCheckResourceAttrPair(tfByNameNode, "configuration_path", tfResNode, "yaml_path"),
					// Reading at revision 1 returns the pipeline as created.
					resource.TestCheckResourceAttr(tfAtVersionNode, "pipeline_version", "1"),
					resource.TestCheckResourceAttr(tfAtVersionNode, "revision", "1"),
					resource.TestCheckResourceAttrPair(tfAtVersionNode, "name", tfResNode, "name"),
					// Capture live evidence for the data-source GET (AC1)
					captureDataPipelineEvidence(tfDataNode),
				),
			},
			// Step 2: idempotency — no perpetual diff (AC3 ExpectNonEmptyPlan:false)
			{
				Config:             hclDataPipelineBasic(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDataPipeline_notFound checks that looking up a pipeline that does not exist is an error,
// not an empty result.
func TestAccDataPipeline_notFound(t *testing.T) {
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

data "betterado_pipeline" "missing" {
  project_id = data.betterado_project.test.id
  name       = %[1]q
}
`, name, SharedFixtureProjectName),
				ExpectError: regexp.MustCompile(`no pipeline named`),
			},
			{
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

data "betterado_pipeline" "missing" {
  project_id  = data.betterado_project.test.id
  pipeline_id = 2147483000
}
`, SharedFixtureProjectName),
				ExpectError: regexp.MustCompile(`Error reading pipeline`),
			},
		},
	})
}

// hclDataPipelineBasic returns a config that creates a betterado_pipeline resource
// and then reads it back via the betterado_pipeline data source, by id, by name and at a revision.
// Uses the standing shared fixture project — no new project is created.
// The pipeline references the default git repo of betterado-standing-demo
// which always contains an azure-pipelines.yml file.
func hclDataPipelineBasic(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}

resource "betterado_pipeline" "test" {
  project_id         = data.betterado_project.test.id
  name               = %[1]q
  folder             = "\\tf-acc"
  configuration_type = "yaml"
  repo_id            = data.betterado_git_repository.test.id
  yaml_path          = "/azure-pipelines.yml"
}

data "betterado_pipeline" "test" {
  project_id  = betterado_pipeline.test.project_id
  pipeline_id = tonumber(betterado_pipeline.test.id)
}

data "betterado_pipeline" "by_name" {
  project_id = betterado_pipeline.test.project_id
  name       = betterado_pipeline.test.name
  folder     = betterado_pipeline.test.folder
}

data "betterado_pipeline" "at_version" {
  project_id       = betterado_pipeline.test.project_id
  pipeline_id      = tonumber(betterado_pipeline.test.id)
  pipeline_version = 1
}
`, name, SharedFixtureProjectName)
}

// captureDataPipelineEvidence performs a real live API GET of the pipeline via
// the data source read-back and persists the response as forge demo live-evidence.
// Best-effort: a capture failure never fails the test.
//
// Satisfies AC1: CaptureLiveEvidence("acceptance-data-pipeline", <GET URL>, <API response>)
func captureDataPipelineEvidence(tfDataNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfDataNode]
		if !ok {
			return nil
		}
		idStr := res.Primary.Attributes["id"]
		pipelineID, err := strconv.Atoi(idStr)
		if err != nil {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]

		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort: client build failure does not fail the test
		}

		pipeline, err := clients.PipelinesClient.GetPipeline(context.Background(), adoPipelines.GetPipelineArgs{
			Project:    &projectID,
			PipelineId: &pipelineID,
		})
		if err != nil || pipeline == nil {
			return nil
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/pipelines/%d?api-version=7.1-preview.1", orgURL, projectID, pipelineID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-pipeline", url, pipeline)
		return nil
	}
}
