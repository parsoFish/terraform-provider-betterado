//go:build (all || data_build_changes) && !exclude_data_build_changes

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const buildChangesRunVar = "build03_changes_run"

func hclBuildChangesDataSource(pipelineName string) string {
	return build03AccRunHCL(pipelineName, buildChangesRunVar) + `
data "betterado_build_changes" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = var.build03_changes_run
}
`
}

func hclBuildChangesDataSourceRange(pipelineName string) string {
	return build03AccRunHCL(pipelineName, buildChangesRunVar) + `
data "betterado_build_changes" "test" {
  project_id    = data.betterado_project.fixture.id
  from_build_id = var.build03_changes_run
  to_build_id   = var.build03_changes_run
}
`
}

func hclBuildChangesDataSourceTop(pipelineName string) string {
	return build03AccRunHCL(pipelineName, buildChangesRunVar) + `
data "betterado_build_changes" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = var.build03_changes_run
  top        = 1
}
`
}

// TestAccBuildChangesDataSource_basic reads the changes of a run of a pipeline the test creates
// (a pipeline that queues a run when created, on the fixture project's repository): directly, as
// the range from that run to itself (a range needs two runs of one pipeline and the test has one;
// the range of a run to itself returns that run's changes), and limited by top. The direct read is
// checked against the API's own answer.
func TestAccBuildChangesDataSource_basic(t *testing.T) {
	build03AccFixtureEnabled(t)
	pipeline := testutils.GenerateResourceName()
	var run build03AccRun
	tf := "data.betterado_build_changes.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuild03AccPipelinesDestroyed,
		Steps: []resource.TestStep{
			{
				Config: build03AccRunHCL(pipeline, buildChangesRunVar),
				Check:  build03AccAwaitRun(t, buildChangesRunVar, &run),
			},
			{
				Config: hclBuildChangesDataSource(pipeline),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrSet(tf, "changes.0.id"),
					resource.TestCheckResourceAttrSet(tf, "changes.0.message"),
					resource.TestCheckResourceAttrSet(tf, "changes.0.type"),
					resource.TestCheckResourceAttrSet(tf, "changes.0.timestamp"),
					resource.TestCheckResourceAttrSet(tf, "changes.0.author_display_name"),
					checkBuildChangesMatchAPI(tf, &run),
				),
			},
			{
				Config:             hclBuildChangesDataSource(pipeline),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBuildChangesDataSourceRange(pipeline),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "changes.0.id"),
					checkBuildChangesMatchAPI(tf, &run),
				),
			},
			{
				Config: hclBuildChangesDataSourceTop(pipeline),
				Check:  resource.TestCheckResourceAttr(tf, "changes.#", "1"),
			},
		},
	})
}

// checkBuildChangesMatchAPI compares the changes the data source returns with the API's.
func checkBuildChangesMatchAPI(tfNode string, run *build03AccRun) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		list, err := clients.BuildClient.GetBuildChanges(clients.Ctx, build.GetBuildChangesArgs{
			Project: converter.String(SharedFixtureProjectName),
			BuildId: converter.Int(run.BuildID),
		})
		if err != nil {
			return fmt.Errorf("reading the changes of build %d: %w", run.BuildID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-changes",
			fmt.Sprintf("%s/%s/_apis/build/builds/%d/changes?api-version=7.1", build03AccOrgURL(), SharedFixtureProjectName, run.BuildID), list)
		count, err := build03AccAttr(s, tfNode, "changes.#")
		if err != nil {
			return err
		}
		if want := fmt.Sprint(len(list.Value)); count != want {
			return fmt.Errorf("changes.# is %s, the API lists %s", count, want)
		}
		for i, change := range list.Value {
			got, err := build03AccAttr(s, tfNode, fmt.Sprintf("changes.%d.id", i))
			if err != nil {
				return err
			}
			if change.Id == nil || *change.Id != got {
				return fmt.Errorf("change %d is %q, the API lists %v", i, got, change.Id)
			}
		}
		if len(list.Value) == 0 {
			return fmt.Errorf("build %d has no changes: the fixture repository's run should carry its commit", run.BuildID)
		}
		return nil
	}
}
