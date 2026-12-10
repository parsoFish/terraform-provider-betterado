//go:build (all || data_build_logs) && !exclude_data_build_logs

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func hclBuildLogs(buildID int) string {
	return build05AccProjectHCL() + fmt.Sprintf(`
data "betterado_build_logs" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = %d
}
`, buildID)
}

// TestAccBuildLogsDataSource_basic lists the logs of a completed run of the shared fixture project
// and compares every log with the API's own list.
func TestAccBuildLogsDataSource_basic(t *testing.T) {
	buildID := build05AccCompletedRun(t)
	tf := "data.betterado_build_logs.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBuildLogs(buildID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "build_id", strconv.Itoa(buildID)),
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrSet(tf, "logs.0.id"),
					resource.TestCheckResourceAttrSet(tf, "logs.0.type"),
					resource.TestCheckResourceAttrSet(tf, "logs.0.line_count"),
					resource.TestCheckResourceAttrSet(tf, "logs.0.created_on"),
					checkBuildLogsMatchAPI(tf, buildID),
				),
			},
			{
				Config:             hclBuildLogs(buildID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkBuildLogsMatchAPI compares the data source with GetBuildLogs.
func checkBuildLogsMatchAPI(tfNode string, buildID int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		want, err := clients.BuildClient.GetBuildLogs(context.Background(), build.GetBuildLogsArgs{
			Project: converter.String(SharedFixtureProjectName),
			BuildId: converter.Int(buildID),
		})
		if err != nil {
			return fmt.Errorf("reading the logs of build %d: %w", buildID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-logs",
			fmt.Sprintf("%s/%s/_apis/build/builds/%d/logs?api-version=7.1", build05AccOrgURL(), SharedFixtureProjectName, buildID), want)
		if want == nil || len(*want) == 0 {
			return fmt.Errorf("build %d has no logs in the API", buildID)
		}
		if err := build05AccCheckAttr(s, tfNode, "logs.#", strconv.Itoa(len(*want))); err != nil {
			return err
		}
		for i, l := range *want {
			pairs := map[string]string{}
			if l.Id != nil {
				pairs["id"] = strconv.Itoa(*l.Id)
			}
			if l.Type != nil {
				pairs["type"] = *l.Type
			}
			if l.LineCount != nil {
				pairs["line_count"] = strconv.FormatUint(*l.LineCount, 10)
			}
			if l.CreatedOn != nil {
				pairs["created_on"] = l.CreatedOn.Time.UTC().Format(time.RFC3339Nano)
			}
			if l.LastChangedOn != nil {
				pairs["last_changed_on"] = l.LastChangedOn.Time.UTC().Format(time.RFC3339Nano)
			}
			for key, v := range pairs {
				if err := build05AccCheckAttr(s, tfNode, fmt.Sprintf("logs.%d.%s", i, key), v); err != nil {
					return err
				}
			}
		}
		return nil
	}
}
