//go:build (all || data_build_run_properties) && !exclude_data_build_run_properties

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func hclBuildRunPropertiesDataSource(pipelineName string, run *build06AccRun, filter string) string {
	return build06AccPipelineHCL(pipelineName) + fmt.Sprintf(`
data "betterado_build_run_properties" "test" {
  project_id = data.betterado_project.test.id
  build_id   = %d
  %s
}
`, run.BuildID, filter)
}

// checkBuildRunPropertiesLive reads the properties of the run straight from the API and fails when
// the client cannot be built or the read fails.
func checkBuildRunPropertiesLive(run *build06AccRun) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the ADO client: %w", err)
		}
		_, err = clients.BuildClient.GetBuildProperties(context.Background(), build.GetBuildPropertiesArgs{
			Project: converter.String(run.ProjectID), BuildId: converter.Int(run.BuildID),
		})
		if err != nil {
			return fmt.Errorf("reading the properties of run %d: %w", run.BuildID, err)
		}
		return nil
	}
}

// TestAccBuildRunPropertiesDataSource_basic runs a pipeline of the test's own, puts a property on
// the run, and reads the run's properties back, whole and through a filter.
func TestAccBuildRunPropertiesDataSource_basic(t *testing.T) {
	pipelineName := testutils.GenerateResourceName()
	run := &build06AccRun{Tag: testutils.GenerateResourceName(), PropName: "build06.owner", PropValue: testutils.GenerateResourceName()}
	node := "data.betterado_build_run_properties.test"
	whole := build06AccLazyConfig(t, func() string {
		if run.BuildID == 0 {
			return ""
		}
		return hclBuildRunPropertiesDataSource(pipelineName, run, "")
	})
	filtered := build06AccLazyConfig(t, func() string {
		if run.BuildID == 0 {
			return ""
		}
		return hclBuildRunPropertiesDataSource(pipelineName, run, fmt.Sprintf("filter = [%q]", run.PropName))
	})
	missing := build06AccLazyConfig(t, func() string {
		if run.BuildID == 0 {
			return ""
		}
		return hclBuildRunPropertiesDataSource(pipelineName, run, `filter = ["build06.absent"]`)
	})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             build06AccCheckPipelineGone,
		Steps: []resource.TestStep{
			{
				Config: build06AccPipelineHCL(pipelineName),
				Check:  build06AccQueueRun(run),
			},
			{
				ConfigFile: whole,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrWith(node, "properties.%", func(v string) error {
						if v == "0" {
							return fmt.Errorf("the run's properties are empty, want %s", run.PropName)
						}
						return nil
					}),
					resource.TestCheckResourceAttrPtr(node, "properties."+run.PropName, &run.PropValue),
					checkBuildRunPropertiesLive(run),
				),
			},
			{
				ConfigFile:         whole,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ConfigFile: filtered,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "properties.%", "1"),
					resource.TestCheckResourceAttrPtr(node, "properties."+run.PropName, &run.PropValue),
				),
			},
			{
				ConfigFile: missing,
				Check:      resource.TestCheckResourceAttr(node, "properties.%", "0"),
			},
		},
	})
}
