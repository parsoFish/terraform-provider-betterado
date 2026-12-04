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

func hclBuildChangesDataSource(repoName, pipelineName string) string {
	return build03AccRepoRunHCL(repoName, pipelineName, buildChangesRunVar, false) + `
data "betterado_build_changes" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = var.build03_changes_run
}
`
}

func hclBuildChangesDataSourceTop(repoName, pipelineName string) string {
	return build03AccRepoRunHCL(repoName, pipelineName, buildChangesRunVar, false) + `
data "betterado_build_changes" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = var.build03_changes_run
  top        = 1
}
`
}

// hclBuildChangesDataSourceRange reads the changes from the first run to the second, which exists
// once the repository has a second commit.
func hclBuildChangesDataSourceRange(repoName, pipelineName string) string {
	return build03AccRepoRunHCL(repoName, pipelineName, buildChangesRunVar, true) + `
data "betterado_build_changes" "test" {
  project_id    = data.betterado_project.fixture.id
  from_build_id = var.build03_changes_run
  to_build_id   = var.build03_changes_run_to
}
`
}

// TestAccBuildChangesDataSource_basic creates a repository, a pipeline on it that runs when
// created, and waits for the completed run. It reads that run's changes (checked against the API's
// own answer) and limited by top. A second commit to the repository triggers a second run of the
// pipeline, and the changes from the first run to the second are read as a range and checked
// against the API's own answer for the range.
func TestAccBuildChangesDataSource_basic(t *testing.T) {
	build03AccFixtureEnabled(t)
	repo := testutils.GenerateResourceName()
	pipeline := testutils.GenerateResourceName()
	var first, second build03AccRun
	tf := "data.betterado_build_changes.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuild03AccPipelinesDestroyed,
		Steps: []resource.TestStep{
			{
				Config: build03AccRepoRunHCL(repo, pipeline, buildChangesRunVar, false),
				Check:  build03AccAwaitRun(t, buildChangesRunVar, &first),
			},
			{
				Config: hclBuildChangesDataSource(repo, pipeline),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrSet(tf, "changes.0.id"),
					resource.TestCheckResourceAttrSet(tf, "changes.0.message"),
					resource.TestCheckResourceAttrSet(tf, "changes.0.type"),
					resource.TestCheckResourceAttrSet(tf, "changes.0.timestamp"),
					resource.TestCheckResourceAttrSet(tf, "changes.0.author_display_name"),
					checkBuildChangesMatchAPI(tf, &first),
				),
			},
			{
				Config:             hclBuildChangesDataSource(repo, pipeline),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBuildChangesDataSourceTop(repo, pipeline),
				Check:  resource.TestCheckResourceAttr(tf, "changes.#", "1"),
			},
			{
				Config: build03AccRepoRunHCL(repo, pipeline, buildChangesRunVar, true),
				Check:  build03AccAwaitSecondRun(t, buildChangesRunVar, &first, &second),
			},
			{
				Config: hclBuildChangesDataSourceRange(repo, pipeline),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "changes.0.id"),
					checkBuildChangesRangeMatchAPI(tf, &first, &second),
				),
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
		return checkBuildChangesRows(s, tfNode, list.Value, fmt.Sprintf("build %d", run.BuildID))
	}
}

// checkBuildChangesRangeMatchAPI compares the changes the data source returns for the range from
// one run to another with the API's answer for the same range.
func checkBuildChangesRangeMatchAPI(tfNode string, from, to *build03AccRun) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		list, err := clients.BuildClient.GetChangesBetweenBuilds(clients.Ctx, build.GetChangesBetweenBuildsArgs{
			Project:     converter.String(SharedFixtureProjectName),
			FromBuildId: converter.Int(from.BuildID),
			ToBuildId:   converter.Int(to.BuildID),
		})
		if err != nil {
			return fmt.Errorf("reading the changes from build %d to build %d: %w", from.BuildID, to.BuildID, err)
		}
		var want []build.Change
		if list != nil {
			want = *list
		}
		return checkBuildChangesRows(s, tfNode, want, fmt.Sprintf("builds %d to %d", from.BuildID, to.BuildID))
	}
}

// checkBuildChangesRows compares the data source's changes with the API's, and requires at least one.
func checkBuildChangesRows(s *terraform.State, tfNode string, want []build.Change, what string) error {
	count, err := build03AccAttr(s, tfNode, "changes.#")
	if err != nil {
		return err
	}
	if got := fmt.Sprint(len(want)); count != got {
		return fmt.Errorf("changes.# is %s, the API lists %s for %s", count, got, what)
	}
	for i, change := range want {
		got, err := build03AccAttr(s, tfNode, fmt.Sprintf("changes.%d.id", i))
		if err != nil {
			return err
		}
		if change.Id == nil || *change.Id != got {
			return fmt.Errorf("change %d is %q, the API lists %v", i, got, change.Id)
		}
	}
	if len(want) == 0 {
		return fmt.Errorf("%s have no changes: the repository's commits should show", what)
	}
	return nil
}
