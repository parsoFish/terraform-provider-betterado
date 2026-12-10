//go:build (all || data_pipeline_runs) && !exclude_data_pipeline_runs

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// pipelineRunsDSRunTimeout bounds how long the test waits for its queued run to finish.
const pipelineRunsDSRunTimeout = 3 * time.Minute

// TestAccDataPipelineRuns_basic creates a pipeline, queues a run on it (no
// resource creates runs, so the run is queued through the SDK), then lists the
// runs of the pipeline through betterado_pipeline_runs.
func TestAccDataPipelineRuns_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfDataNode := "data.betterado_pipeline_runs.test"
	var queuedRunID int

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDataPipelineRunsPipelineGone,
		Steps: []resource.TestStep{
			// Step 1: create the pipeline; the check queues one run on it.
			{
				Config: hclDataPipelineRunsPipeline(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("betterado_pipeline.test", "id"),
					queueDataPipelineRunsRun("betterado_pipeline.test", &queuedRunID),
				),
			},
			// Step 2: the data source lists the queued run.
			{
				Config: hclDataPipelineRunsList(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfDataNode, "id"),
					resource.TestCheckResourceAttrPair(tfDataNode, "pipeline_id", "betterado_pipeline.test", "id"),
					resource.TestCheckResourceAttr(tfDataNode, "runs.#", "1"),
					checkDataPipelineRunsListsRun(tfDataNode, &queuedRunID),
					resource.TestCheckResourceAttrSet(tfDataNode, "runs.0.state"),
					resource.TestCheckResourceAttrSet(tfDataNode, "runs.0.created_date"),
				),
			},
			// Step 3: idempotency.
			{
				Config:             hclDataPipelineRunsList(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclDataPipelineRunsPipeline(name string) string {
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
  folder             = "\\tf-acc-runs"
  configuration_type = "yaml"
  repo_id            = data.betterado_git_repository.test.id
  yaml_path          = "/azure-pipelines.yml"
}
`, name, SharedFixtureProjectName)
}

func hclDataPipelineRunsList(name string) string {
	return hclDataPipelineRunsPipeline(name) + `
data "betterado_pipeline_runs" "test" {
  project_id  = betterado_pipeline.test.project_id
  pipeline_id = tonumber(betterado_pipeline.test.id)
}
`
}

// queueDataPipelineRunsRun queues a run on the pipeline in state and waits
// (bounded) for it to finish, so the pipeline is not deleted under a live run.
func queueDataPipelineRunsRun(tfResNode string, runID *int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfResNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfResNode)
		}
		pipelineID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("pipeline ID %q cannot be parsed: %v", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("queueDataPipelineRunsRun: build client: %v", err)
		}
		run, err := clients.PipelinesClient.RunPipeline(context.Background(), adoPipelines.RunPipelineArgs{
			Project:       &projectID,
			PipelineId:    &pipelineID,
			RunParameters: &adoPipelines.RunPipelineParameters{},
		})
		if err != nil {
			return fmt.Errorf("queueDataPipelineRunsRun: RunPipeline: %v", err)
		}
		if run == nil || run.Id == nil {
			return fmt.Errorf("queueDataPipelineRunsRun: RunPipeline returned no run")
		}
		*runID = *run.Id

		deadline := time.Now().Add(pipelineRunsDSRunTimeout)
		for time.Now().Before(deadline) {
			time.Sleep(10 * time.Second)
			r, err := clients.PipelinesClient.GetRun(context.Background(), adoPipelines.GetRunArgs{
				Project:    &projectID,
				PipelineId: &pipelineID,
				RunId:      run.Id,
			})
			if err != nil || r == nil || r.State == nil {
				continue
			}
			if *r.State == adoPipelines.RunStateValues.Completed || *r.State == adoPipelines.RunStateValues.Canceling {
				break
			}
		}
		return nil
	}
}

// checkDataPipelineRunsListsRun asserts the queued run is the listed run, with
// the name the API reports for it, and persists the API list as live evidence.
func checkDataPipelineRunsListsRun(tfDataNode string, runID *int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfDataNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfDataNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		pipelineID, err := strconv.Atoi(res.Primary.Attributes["pipeline_id"])
		if err != nil {
			return fmt.Errorf("pipeline_id %q cannot be parsed: %v", res.Primary.Attributes["pipeline_id"], err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("checkDataPipelineRunsListsRun: build client: %v", err)
		}
		runs, err := clients.PipelinesClient.ListRuns(context.Background(), adoPipelines.ListRunsArgs{Project: &projectID, PipelineId: &pipelineID})
		if err != nil {
			return fmt.Errorf("checkDataPipelineRunsListsRun: ListRuns: %v", err)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/pipelines/%d/runs?api-version=7.1-preview.1", orgURL, projectID, pipelineID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-pipeline-runs", url, runs)

		if runs == nil || len(*runs) != 1 || (*runs)[0].Id == nil || *(*runs)[0].Id != *runID {
			return fmt.Errorf("API runs %v do not hold exactly the queued run %d", runs, *runID)
		}
		return resource.TestCheckTypeSetElemNestedAttrs(tfDataNode, "runs.*", map[string]string{
			"id":   strconv.Itoa(*runID),
			"name": *(*runs)[0].Name,
		})(s)
	}
}

func checkDataPipelineRunsPipelineGone(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("checkDataPipelineRunsPipelineGone: build client: %v", err)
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
