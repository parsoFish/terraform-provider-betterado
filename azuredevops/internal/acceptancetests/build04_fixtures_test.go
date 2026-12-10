//go:build all || resource_build_settings || data_build_settings || data_build_timeline || data_build_work_items || data_build_attachments || data_build || data_build_definition_revisions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// build04AccFixtureRunsRead is how many of the shared project's completed runs the run tests look at.
const build04AccFixtureRunsRead = 200

// build04AccProjectHCL declares the shared fixture project every build04 test works in.
func build04AccProjectHCL() string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %q
}
`, SharedFixtureProjectName)
}

func build04AccOrgURL() string {
	return strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
}

// build04AccClient builds the direct API client, failing the test when it cannot.
func build04AccClient(t *testing.T) *client.AggregatedClient {
	t.Helper()
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building the ADO client: %v", err)
	}
	return clients
}

// build04AccCompletedRuns returns the completed runs of the shared fixture project, oldest first,
// and skips the test when the project has none. The service returns nothing for an ascending
// query order, so the order is applied here.
func build04AccCompletedRuns(t *testing.T) []build.Build {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	testutils.PreCheck(t, nil)
	clients := build04AccClient(t)
	got, err := clients.BuildClient.GetBuilds(context.Background(), build.GetBuildsArgs{
		Project:      converter.String(SharedFixtureProjectName),
		StatusFilter: &build.BuildStatusValues.Completed,
		Top:          converter.Int(build04AccFixtureRunsRead),
	})
	if err != nil {
		t.Fatalf("listing the completed runs of %s: %v", SharedFixtureProjectName, err)
	}
	runs := []build.Build{}
	for _, run := range got.Value {
		if run.Id != nil {
			runs = append(runs, run)
		}
	}
	if len(runs) == 0 {
		t.Skipf("%s has no completed run to read", SharedFixtureProjectName)
	}
	sort.Slice(runs, func(i, j int) bool { return *runs[i].Id < *runs[j].Id })
	return runs
}

// build04AccStageRun returns the oldest completed run whose timeline has a stage and whose first
// record carries everything the timeline test asserts of it (an ID, a type, a state and a start time),
// and the reference name of that stage. It skips the test when no run has one.
//
// The fit is checked because the runs are whatever the shared project holds: the 200 newest, which
// shift as other tests add runs. A run cancelled or failed before its first record started has a
// first record with no start time, and picking it made this test fail in a full run and pass alone.
func build04AccStageRun(t *testing.T, runs []build.Build) (build.Build, string) {
	t.Helper()
	clients := build04AccClient(t)
	for _, run := range runs {
		timeline, err := clients.BuildClient.GetBuildTimeline(context.Background(), build.GetBuildTimelineArgs{
			Project: converter.String(SharedFixtureProjectName), BuildId: run.Id,
		})
		if err != nil || timeline == nil || timeline.Records == nil || len(*timeline.Records) == 0 {
			continue
		}
		if timeline.Id == nil || timeline.ChangeId == nil || timeline.LastChangedOn == nil {
			continue
		}
		first := (*timeline.Records)[0]
		if first.Id == nil || first.Type == nil || first.State == nil || first.StartTime == nil {
			continue
		}
		for _, record := range *timeline.Records {
			if record.Type != nil && *record.Type == "Stage" && record.RefName != nil && *record.RefName != "" {
				return run, *record.RefName
			}
		}
	}
	t.Skipf("none of the completed runs of %s has a stage in a timeline whose first record started", SharedFixtureProjectName)
	return build.Build{}, ""
}

// build04AccAttachmentType is the attachment type the fixture pipeline uploads.
const build04AccAttachmentType = "build04-report"

// build04AccAttachmentName is the name of the attachment the fixture pipeline uploads.
const build04AccAttachmentName = "build04-note.md"

// build04AccPipelineYAML is a pipeline that uploads one attachment (build04AccAttachmentType) to its run.
// It needs no sources, so it skips the checkout (`checkout: none`): the standing project's build identity
// cannot read repositories (TF401019). The attachment is a file the job writes in its temp directory.
const build04AccPipelineYAML = `pool:
  vmImage: ubuntu-latest

steps:
  - checkout: none
  - bash: |
      echo "build04 attachment" > "$(Agent.TempDirectory)/` + build04AccAttachmentName + `"
      echo "##vso[task.addattachment type=` + build04AccAttachmentType + `;name=` + build04AccAttachmentName + `]$(Agent.TempDirectory)/` + build04AccAttachmentName + `"
`

// build04AccRunTimeout bounds how long a test waits for the first run of its pipeline to complete.
const build04AccRunTimeout = 10 * time.Minute

// build04AccRunHCL declares the shared fixture project, a repository of the test's own that holds
// build04AccPipelineYAML, and a pipeline on it that queues a run when it is created.
func build04AccRunHCL(repoName, pipelineName string) string {
	return build04AccRunHCLCommit(repoName, pipelineName, "null")
}

// build04AccRunHCLCommit is build04AccRunHCL with the commit message of the pipeline file: commitExpr
// is an HCL expression, `null` for the service's default message.
func build04AccRunHCLCommit(repoName, pipelineName, commitExpr string) string {
	return build04AccProjectHCL() + fmt.Sprintf(`
resource "betterado_git_repository" "run" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_file" "pipeline" {
  repository_id  = betterado_git_repository.run.id
  branch         = "refs/heads/master"
  file           = "azure-pipelines.yml"
  content        = %[3]q
  commit_message = %[4]s
}

resource "betterado_build_definition" "run" {
  project_id     = data.betterado_project.fixture.id
  name           = %[2]q
  skip_first_run = false

  repository {
    repo_type   = "TfsGit"
    repo_id     = betterado_git_repository.run.id
    branch_name = "refs/heads/master"
    yml_path    = "azure-pipelines.yml"
  }

  depends_on = [betterado_git_repository_file.pipeline]
}
`, repoName, pipelineName, build04AccPipelineYAML, commitExpr)
}

// build04AccRun is a completed run of the pipeline a test created.
type build04AccRun struct {
	BuildID      int
	DefinitionID int
	Result       string
}

// build04AccAwaitRun waits until the pipeline the first step created has a completed run and
// stores it in *run. Terraform cannot queue a run and name it in one apply, so the run comes from
// the pipeline's first-run switch.
func build04AccAwaitRun(run *build04AccRun) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		node, ok := s.RootModule().Resources["betterado_build_definition.run"]
		if !ok {
			return fmt.Errorf("betterado_build_definition.run not found in state")
		}
		defID, err := strconv.Atoi(node.Primary.ID)
		if err != nil {
			return fmt.Errorf("pipeline id %q is not a number", node.Primary.ID)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		deadline := time.Now().Add(build04AccRunTimeout)
		for {
			got, listErr := clients.BuildClient.GetBuilds(context.Background(), build.GetBuildsArgs{
				Project:      converter.String(SharedFixtureProjectName),
				Definitions:  &[]int{defID},
				StatusFilter: &build.BuildStatusValues.Completed,
				Top:          converter.Int(1),
			})
			if listErr != nil {
				return fmt.Errorf("listing the runs of pipeline %d: %w", defID, listErr)
			}
			if len(got.Value) > 0 && got.Value[0].Id != nil {
				*run = build04AccRun{BuildID: *got.Value[0].Id, DefinitionID: defID}
				if got.Value[0].Result != nil {
					run.Result = string(*got.Value[0].Result)
				}
				return nil
			}
			if !time.Now().Before(deadline) {
				return fmt.Errorf("pipeline %d had no completed run after %s", defID, build04AccRunTimeout)
			}
			time.Sleep(10 * time.Second)
		}
	}
}

// checkBuild04AccRunFixtureDestroyed asserts the pipeline and the repository of the run fixture are gone.
func checkBuild04AccRunFixtureDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return err
	}
	for address, res := range s.RootModule().Resources {
		if strings.HasPrefix(address, "data.") {
			continue
		}
		project := res.Primary.Attributes["project_id"]
		switch res.Type {
		case "betterado_git_repository":
			repoID := res.Primary.ID
			err = testutils.EventuallyGone(func() error {
				_, getErr := clients.GitReposClient.GetRepository(context.Background(), git.GetRepositoryArgs{RepositoryId: &repoID, Project: &project})
				return build04AccGone(getErr, "repository "+repoID)
			})
		case "betterado_build_definition":
			defID, convErr := strconv.Atoi(res.Primary.ID)
			if convErr != nil {
				return fmt.Errorf("pipeline id %q is not a number", res.Primary.ID)
			}
			err = testutils.EventuallyGone(func() error {
				_, getErr := clients.BuildClient.GetDefinition(context.Background(), build.GetDefinitionArgs{Project: &project, DefinitionId: &defID})
				return build04AccGone(getErr, fmt.Sprintf("pipeline %d", defID))
			})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// build04AccGone turns the error of a lookup of a deleted object into the result of a destroy
// check: nil for not found, an error while it is still served, the error itself for any other failure.
func build04AccGone(lookupErr error, what string) error {
	if lookupErr == nil {
		return fmt.Errorf("%s still exists", what)
	}
	if utils.ResponseWasNotFound(lookupErr) {
		return nil
	}
	return lookupErr
}
