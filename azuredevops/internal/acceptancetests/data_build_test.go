//go:build (all || data_build) && !exclude_data_build

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func hclBuildDataSource(repoName, pipelineName string) string {
	return build04AccRunHCL(repoName, pipelineName) + `
data "betterado_build" "latest" {
  project_id = data.betterado_project.fixture.id
  definition = betterado_build_definition.run.id
}

data "betterado_build" "branch" {
  project_id  = data.betterado_project.fixture.id
  definition  = betterado_build_definition.run.id
  branch_name = "refs/heads/master"
}

data "betterado_build" "byid" {
  project_id = data.betterado_project.fixture.id
  build_id   = data.betterado_build.latest.build_id
}
`
}

// TestAccBuildDataSource_basic creates a repository and a pipeline on it that runs when created,
// waits for the completed run, and reads that run three ways: as the latest of the pipeline, as the
// latest on its branch, and by its ID. Each is checked against the service's own answer.
func TestAccBuildDataSource_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	repo, pipeline := testutils.GenerateResourceName(), testutils.GenerateResourceName()
	var run build04AccRun
	latest := "data.betterado_build.latest"
	branch := "data.betterado_build.branch"
	byID := "data.betterado_build.byid"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuild04AccRunFixtureDestroyed,
		Steps: []resource.TestStep{
			{
				Config: build04AccRunHCL(repo, pipeline),
				Check:  build04AccAwaitRun(&run),
			},
			{
				Config: hclBuildDataSource(repo, pipeline),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(latest, "id"),
					resource.TestCheckResourceAttr(latest, "status", "completed"),
					resource.TestCheckResourceAttrSet(latest, "result"),
					resource.TestCheckResourceAttrSet(latest, "build_number"),
					resource.TestCheckResourceAttr(latest, "source_branch", "refs/heads/master"),
					resource.TestCheckResourceAttrSet(latest, "source_version"),
					resource.TestCheckResourceAttrSet(latest, "queue_time"),
					resource.TestCheckResourceAttrSet(latest, "start_time"),
					resource.TestCheckResourceAttrSet(latest, "finish_time"),
					resource.TestCheckResourceAttrSet(latest, "url"),
					resource.TestCheckResourceAttrSet(latest, "web_url"),
					resource.TestCheckResourceAttr(latest, "definition_name", pipeline),
					resource.TestCheckResourceAttrPair(latest, "definition_id", "betterado_build_definition.run", "id"),
					resource.TestCheckResourceAttrPair(latest, "repository_id", "betterado_git_repository.run", "id"),
					resource.TestCheckResourceAttr(latest, "repository_type", "TfsGit"),
					resource.TestCheckResourceAttrSet(latest, "requested_for.display_name"),
					resource.TestCheckResourceAttrSet(latest, "requested_by.id"),
					resource.TestCheckResourceAttr(latest, "tags.#", "0"),
					resource.TestCheckResourceAttrPair(branch, "build_id", latest, "build_id"),
					resource.TestCheckResourceAttrPair(byID, "build_number", latest, "build_number"),
					resource.TestCheckResourceAttrPair(byID, "source_version", latest, "source_version"),
					resource.TestCheckResourceAttrPair(byID, "id", latest, "id"),
					checkBuildMatchesAPI(latest, &run),
				),
			},
			{
				Config:             hclBuildDataSource(repo, pipeline),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkBuildMatchesAPI compares the run the data source returns with the service's answer for the
// run the test waited for.
func checkBuildMatchesAPI(tfNode string, run *build04AccRun) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		got, err := clients.BuildClient.GetBuild(context.Background(), build.GetBuildArgs{
			Project: converter.String(SharedFixtureProjectName), BuildId: converter.Int(run.BuildID),
		})
		if err != nil {
			return fmt.Errorf("reading build %d: %w", run.BuildID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build",
			fmt.Sprintf("%s/%s/_apis/build/builds/%d?api-version=7.1", build04AccOrgURL(), SharedFixtureProjectName, run.BuildID), got)
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(tfNode, "build_id", fmt.Sprint(run.BuildID)),
			resource.TestCheckResourceAttr(tfNode, "build_number", *got.BuildNumber),
			resource.TestCheckResourceAttr(tfNode, "source_version", *got.SourceVersion),
			resource.TestCheckResourceAttr(tfNode, "result", string(*got.Result)),
			resource.TestCheckResourceAttr(tfNode, "reason", string(*got.Reason)),
			resource.TestCheckResourceAttr(tfNode, "definition_revision", fmt.Sprint(*got.Definition.Revision)),
		)(s)
	}
}
