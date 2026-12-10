//go:build (all || data_pipelines) && !exclude_data_pipelines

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
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// TestAccDataPipelines_basic creates a pipeline in the shared fixture project
// and lists the pipelines of the project through betterado_pipelines.
func TestAccDataPipelines_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfResNode := "betterado_pipeline.test"
	tfDataNode := "data.betterado_pipelines.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDataPipelinesPipelineGone,
		Steps: []resource.TestStep{
			{
				Config: hclDataPipelinesBasic(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfDataNode, "id"),
					resource.TestCheckResourceAttrPair(tfDataNode, "id", tfResNode, "project_id"),
					checkDataPipelinesListsPipeline(tfDataNode, tfResNode, name, `\tf-acc-list`),
					captureDataPipelinesEvidence(tfDataNode),
				),
			},
			{
				Config:             hclDataPipelinesBasic(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclDataPipelinesBasic(name string) string {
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
  folder             = "\\tf-acc-list"
  configuration_type = "yaml"
  repo_id            = data.betterado_git_repository.test.id
  yaml_path          = "/azure-pipelines.yml"
}

data "betterado_pipelines" "test" {
  project_id = betterado_pipeline.test.project_id
}
`, name, SharedFixtureProjectName)
}

// checkDataPipelinesListsPipeline asserts that the data source lists the
// pipeline the test created, with the name, folder and revision written.
func checkDataPipelinesListsPipeline(tfDataNode, tfResNode, name, folder string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfResNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfResNode)
		}
		return resource.TestCheckTypeSetElemNestedAttrs(tfDataNode, "pipelines.*", map[string]string{
			"id":       res.Primary.ID,
			"name":     name,
			"folder":   folder,
			"revision": res.Primary.Attributes["revision"],
		})(s)
	}
}

// captureDataPipelinesEvidence reads the list through the API and persists it as live evidence.
func captureDataPipelinesEvidence(tfDataNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfDataNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfDataNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("captureDataPipelinesEvidence: build client: %v", err)
		}
		list, err := clients.PipelinesClient.ListPipelines(context.Background(), adoPipelines.ListPipelinesArgs{Project: &projectID})
		if err != nil {
			return fmt.Errorf("captureDataPipelinesEvidence: ListPipelines: %v", err)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/pipelines?api-version=7.1-preview.1", orgURL, projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-pipelines", url, list)
		return nil
	}
}

func checkDataPipelinesPipelineGone(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("checkDataPipelinesPipelineGone: build client: %v", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_pipeline" {
			continue
		}
		pipelineID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("pipeline ID %q cannot be parsed: %v", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			_, err := clients.PipelinesClient.GetPipeline(context.Background(), adoPipelines.GetPipelineArgs{
				Project:    &projectID,
				PipelineId: &pipelineID,
			})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("error reading pipeline %d after destroy: %v", pipelineID, err)
			}
			return fmt.Errorf("pipeline %d still exists after destroy", pipelineID)
		}); err != nil {
			return err
		}
	}
	return nil
}
