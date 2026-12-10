//go:build (all || data_pipeline_run_logs) && !exclude_data_pipeline_run_logs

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
)

const pipelineRunLogsNode = "data.betterado_pipeline_run_logs.test"

// TestAccDataPipelineRunLogs_basic queues a run of a pipeline, waits for it, and reads its logs with the
// data source, comparing every log with what the service reports.
func TestAccDataPipelineRunLogs_basic(t *testing.T) {
	pipelineRunFixtureTest(t, false,
		func(pipelineID, runID, _ string) string {
			return fmt.Sprintf(`
data "betterado_pipeline_run_logs" "test" {
  project_id  = data.betterado_project.test.id
  pipeline_id = %[1]s
  run_id      = %[2]s
}
`, pipelineID, runID)
		},
		func(fixture *pipelineRunFixture) resource.TestCheckFunc {
			return func(s *terraform.State) error {
				ds, ok := s.RootModule().Resources[pipelineRunLogsNode]
				if !ok {
					return fmt.Errorf("%s is not in the state", pipelineRunLogsNode)
				}
				attrs := ds.Primary.Attributes
				clients, err := getDirectClient()
				if err != nil {
					return fmt.Errorf("building the direct client: %w", err)
				}
				collection, err := clients.PipelinesClient.ListLogs(context.Background(), adoPipelines.ListLogsArgs{
					Project: &fixture.projectID, PipelineId: &fixture.pipelineID, RunId: &fixture.runID,
				})
				if err != nil {
					return fmt.Errorf("listing the logs of run %d: %w", fixture.runID, err)
				}
				if collection == nil || collection.Logs == nil || len(*collection.Logs) == 0 {
					return fmt.Errorf("the service lists no log for run %d", fixture.runID)
				}
				logs := *collection.Logs
				if attrs["logs.#"] != strconv.Itoa(len(logs)) {
					return fmt.Errorf("the data source has %s logs, the service %d", attrs["logs.#"], len(logs))
				}
				sawLines := false
				for i, l := range logs {
					prefix := fmt.Sprintf("logs.%d.", i)
					if l.Id == nil || attrs[prefix+"id"] != strconv.Itoa(*l.Id) {
						return fmt.Errorf("log %d: the data source has id %q, the service %v", i, attrs[prefix+"id"], l.Id)
					}
					if l.LineCount == nil || attrs[prefix+"line_count"] != strconv.FormatUint(*l.LineCount, 10) {
						return fmt.Errorf("log %d: the data source has %q lines, the service %v", i, attrs[prefix+"line_count"], l.LineCount)
					}
					if attrs[prefix+"created_on"] == "" || attrs[prefix+"last_changed_on"] == "" {
						return fmt.Errorf("log %d has no timestamps in the data source: %v", i, attrs)
					}
					sawLines = sawLines || *l.LineCount > 0
				}
				if !sawLines {
					return fmt.Errorf("none of the %d logs of a completed run has a line", len(logs))
				}
				orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
				url := fmt.Sprintf("%s/%s/_apis/pipelines/%d/runs/%d/logs?api-version=7.1-preview.1", orgURL, fixture.projectID, fixture.pipelineID, fixture.runID)
				_ = testutils.CaptureLiveEvidence("acceptance-data-pipeline_run_logs", url, collection)
				return nil
			}
		})
}
