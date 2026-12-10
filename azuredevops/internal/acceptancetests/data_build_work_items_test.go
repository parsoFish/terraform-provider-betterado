//go:build (all || data_build_work_items) && !exclude_data_build_work_items

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func hclBuildWorkItemsDataSource(buildID, fromID, toID int) string {
	return build04AccProjectHCL() + fmt.Sprintf(`
data "betterado_build_work_items" "run" {
  project_id = data.betterado_project.fixture.id
  build_id   = %[1]d
  top        = 10
}

data "betterado_build_work_items" "range" {
  project_id    = data.betterado_project.fixture.id
  from_build_id = %[2]d
  to_build_id   = %[3]d
}
`, buildID, fromID, toID)
}

// TestAccBuildWorkItemsDataSource_basic reads the work items linked to a completed run of the
// fixture project, and the work items between two completed runs, and checks both against the
// service's own answer. The runs link no work item, so both lists are what the service says they are:
// empty. The two runs of the range belong to one definition, as the service requires.
func TestAccBuildWorkItemsDataSource_basic(t *testing.T) {
	runs := build04AccCompletedRuns(t)
	buildID := *runs[0].Id
	fromID, toID := build04AccRunPair(runs)
	run := "data.betterado_build_work_items.run"
	between := "data.betterado_build_work_items.range"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBuildWorkItemsDataSource(buildID, fromID, toID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(run, "id", regexp.MustCompile(fmt.Sprintf(`/%d$`, buildID))),
					resource.TestMatchResourceAttr(between, "id", regexp.MustCompile(fmt.Sprintf(`/%d\.\.%d$`, fromID, toID))),
					resource.TestCheckResourceAttrSet(run, "work_items.#"),
					resource.TestCheckResourceAttrSet(between, "work_items.#"),
					checkBuildWorkItemsMatchAPI(run, between, buildID, fromID, toID),
				),
			},
			{
				Config:             hclBuildWorkItemsDataSource(buildID, fromID, toID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func checkBuildWorkItemsMatchAPI(run, between string, buildID, fromID, toID int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		project := converter.String(SharedFixtureProjectName)
		forRun, err := clients.BuildClient.GetBuildWorkItemsRefs(context.Background(), build.GetBuildWorkItemsRefsArgs{
			Project: project, BuildId: converter.Int(buildID), Top: converter.Int(10),
		})
		if err != nil {
			return fmt.Errorf("reading the work items of build %d: %w", buildID, err)
		}
		forRange, err := clients.BuildClient.GetWorkItemsBetweenBuilds(context.Background(), build.GetWorkItemsBetweenBuildsArgs{
			Project: project, FromBuildId: converter.Int(fromID), ToBuildId: converter.Int(toID),
		})
		if err != nil {
			return fmt.Errorf("reading the work items between builds %d and %d: %w", fromID, toID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-work-items",
			fmt.Sprintf("%s/%s/_apis/build/builds/%d/workitems?api-version=7.1-preview.2", build04AccOrgURL(), SharedFixtureProjectName, buildID), forRun)
		checks := []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(run, "work_items.#", fmt.Sprint(len(*forRun))),
			resource.TestCheckResourceAttr(between, "work_items.#", fmt.Sprint(len(*forRange))),
		}
		for i, ref := range *forRun {
			checks = append(checks, resource.TestCheckResourceAttr(run, fmt.Sprintf("work_items.%d.id", i), *ref.Id))
		}
		return resource.ComposeTestCheckFunc(checks...)(s)
	}
}

// build04AccRunPair returns the oldest and the newest of the runs of one definition: the service
// only compares runs of the same definition. Without two runs of one definition it is the oldest
// run twice.
func build04AccRunPair(runs []build.Build) (from, to int) {
	byDefinition := map[int][]int{}
	for _, run := range runs {
		if run.Definition != nil && run.Definition.Id != nil {
			byDefinition[*run.Definition.Id] = append(byDefinition[*run.Definition.Id], *run.Id)
		}
	}
	for _, ids := range byDefinition {
		if len(ids) >= 2 && (from == 0 || ids[0] < from) {
			from, to = ids[0], ids[len(ids)-1]
		}
	}
	if from == 0 {
		return *runs[0].Id, *runs[0].Id
	}
	return from, to
}

func hclBuildWorkItemsLinkedFixture(repoName, pipelineName, title string) string {
	return build04AccRunHCLCommit(repoName, pipelineName, `"fix #${betterado_workitem.linked.id}"`) + fmt.Sprintf(`
resource "betterado_workitem" "linked" {
  project_id = data.betterado_project.fixture.id
  title      = %q
  type       = "Issue"
}
`, title)
}

func hclBuildWorkItemsLinked(repoName, pipelineName, title string) string {
	return hclBuildWorkItemsLinkedFixture(repoName, pipelineName, title) + `
data "betterado_build" "latest" {
  project_id = data.betterado_project.fixture.id
  definition = betterado_build_definition.run.id
}

data "betterado_build_work_items" "linked" {
  project_id = data.betterado_project.fixture.id
  build_id   = data.betterado_build.latest.build_id
}
`
}

// TestAccBuildWorkItemsDataSource_linked creates a work item, a repository whose first commit
// mentions it, and a pipeline on that repository that runs when created. The completed run links the
// work item, and the data source returns it.
func TestAccBuildWorkItemsDataSource_linked(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	repo, pipeline, title := testutils.GenerateResourceName(), testutils.GenerateResourceName(), testutils.GenerateResourceName()
	var run build04AccRun
	ds := "data.betterado_build_work_items.linked"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuild04AccRunFixtureDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclBuildWorkItemsLinkedFixture(repo, pipeline, title),
				Check:  build04AccAwaitRun(&run),
			},
			{
				Config: hclBuildWorkItemsLinked(repo, pipeline, title),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "work_items.#", "1"),
					resource.TestCheckResourceAttrPair(ds, "work_items.0.id", "betterado_workitem.linked", "id"),
					resource.TestCheckResourceAttrSet(ds, "work_items.0.url"),
				),
			},
			{
				Config:             hclBuildWorkItemsLinked(repo, pipeline, title),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
