//go:build (all || data_build_run_tags) && !exclude_data_build_run_tags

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

func hclBuildRunTagsDataSource(pipelineName string, run *build06AccRun) string {
	return build06AccPipelineHCL(pipelineName) + fmt.Sprintf(`
data "betterado_build_run_tags" "test" {
  project_id = data.betterado_project.test.id
  build_id   = %d
}
`, run.BuildID)
}

func checkBuildRunTagsLive(run *build06AccRun) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the ADO client: %w", err)
		}
		got, err := clients.BuildClient.GetBuildTags(context.Background(), build.GetBuildTagsArgs{
			Project: converter.String(run.ProjectID), BuildId: converter.Int(run.BuildID),
		})
		if err != nil {
			return fmt.Errorf("reading the tags of run %d: %w", run.BuildID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-run-tags",
			fmt.Sprintf("build/builds/%d/tags", run.BuildID), got)
		if got == nil || len(*got) != 1 || (*got)[0] != run.Tag {
			return fmt.Errorf("the API lists %v for run %d, want [%s]", got, run.BuildID, run.Tag)
		}
		return nil
	}
}

// TestAccBuildRunTagsDataSource_basic runs a pipeline of the test's own, tags the run, and reads
// the run's tags back.
func TestAccBuildRunTagsDataSource_basic(t *testing.T) {
	pipelineName := testutils.GenerateResourceName()
	run := &build06AccRun{Tag: testutils.GenerateResourceName(), PropName: "build06.owner", PropValue: "acceptance"}
	node := "data.betterado_build_run_tags.test"
	stepConfig := build06AccLazyConfig(t, func() string {
		if run.BuildID == 0 {
			return ""
		}
		return hclBuildRunTagsDataSource(pipelineName, run)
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
				ConfigFile: stepConfig,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "tags.#", "1"),
					resource.TestCheckTypeSetElemAttr(node, "tags.*", run.Tag),
					checkBuildRunTagsLive(run),
				),
			},
			{
				ConfigFile:         stepConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
