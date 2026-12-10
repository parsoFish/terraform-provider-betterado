//go:build (all || data_pipeline_run_log) && !exclude_data_pipeline_run_log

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

const pipelineRunLogNode = "data.betterado_pipeline_run_log.test"

// TestAccDataPipelineRunLog_basic queues a run of a pipeline, waits for it, and reads one of its logs with
// the data source, comparing it with what the service reports for that log.
func TestAccDataPipelineRunLog_basic(t *testing.T) {
	pipelineRunFixtureTest(t, false,
		func(pipelineID, runID, logID string) string {
			return fmt.Sprintf(`
data "betterado_pipeline_run_log" "test" {
  project_id  = data.betterado_project.test.id
  pipeline_id = %[1]s
  run_id      = %[2]s
  log_id      = %[3]s
}
`, pipelineID, runID, logID)
		},
		func(fixture *pipelineRunFixture) resource.TestCheckFunc {
			return func(s *terraform.State) error {
				ds, ok := s.RootModule().Resources[pipelineRunLogNode]
				if !ok {
					return fmt.Errorf("%s is not in the state", pipelineRunLogNode)
				}
				attrs := ds.Primary.Attributes
				logID := fixture.logIDs[0]
				if attrs["log_id"] != strconv.Itoa(logID) {
					return fmt.Errorf("the data source has log_id %q, expected %d", attrs["log_id"], logID)
				}
				clients, err := getDirectClient()
				if err != nil {
					return fmt.Errorf("building the direct client: %w", err)
				}
				l, err := clients.PipelinesClient.GetLog(context.Background(), adoPipelines.GetLogArgs{
					Project: &fixture.projectID, PipelineId: &fixture.pipelineID, RunId: &fixture.runID, LogId: &logID,
				})
				if err != nil {
					return fmt.Errorf("reading log %d of run %d: %w", logID, fixture.runID, err)
				}
				if l == nil || l.LineCount == nil || attrs["line_count"] != strconv.FormatUint(*l.LineCount, 10) {
					return fmt.Errorf("the data source has %q lines, the service %v", attrs["line_count"], l)
				}
				if attrs["created_on"] == "" || attrs["last_changed_on"] == "" {
					return fmt.Errorf("the data source has no timestamps: %v", attrs)
				}
				orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
				url := fmt.Sprintf("%s/%s/_apis/pipelines/%d/runs/%d/logs/%d?api-version=7.1-preview.1", orgURL, fixture.projectID, fixture.pipelineID, fixture.runID, logID)
				_ = testutils.CaptureLiveEvidence("acceptance-data-pipeline_run_log", url, l)
				return nil
			}
		})
}
