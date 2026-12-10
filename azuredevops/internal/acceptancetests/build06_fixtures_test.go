//go:build all || data_build_run_properties || data_build_run_tags || data_build_source_branches || data_build_source_providers || data_build_source_pull_request || data_build_source_repositories

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// build06AccRunWait bounds how long a test waits for the run of its pipeline to complete.
const build06AccRunWait = 5 * time.Minute

// build06AccRunPoll is how often a test looks at its run while it waits.
const build06AccRunPoll = 5 * time.Second

// build06AccProjectHCL declares the shared fixture project every build06 test works in.
func build06AccProjectHCL() string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}
`, SharedFixtureProjectName)
}

// build06AccRepoHCL declares a Git repository, with a first commit, and a branch cut from its
// default branch, in the shared fixture project.
func build06AccRepoHCL(repoName, branchName string) string {
	return build06AccProjectHCL() + fmt.Sprintf(`
resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_branch" "test" {
  repository_id = betterado_git_repository.test.id
  name          = %[2]q
  ref_branch    = betterado_git_repository.test.default_branch
}
`, repoName, branchName)
}

// build06AccPipelineHCL declares a YAML pipeline on the shared project's own repository.
func build06AccPipelineHCL(pipelineName string) string {
	return build06AccProjectHCL() + fmt.Sprintf(`
data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}

resource "betterado_pipeline" "test" {
  project_id         = data.betterado_project.test.id
  name               = %[1]q
  configuration_type = "yaml"
  repo_id            = data.betterado_git_repository.test.id
  yaml_path          = "/azure-pipelines.yml"
}
`, pipelineName, SharedFixtureProjectName)
}

// build06AccProviderBlock is the required_providers block a ConfigFile step must carry itself:
// the framework only injects it into steps that use Config. It names the provider the same way the
// framework does.
func build06AccProviderBlock() string {
	host := "registry.terraform.io"
	if v := os.Getenv("TF_ACC_PROVIDER_HOST"); v != "" {
		host = strings.TrimSuffix(v, "/")
	}
	namespace := "hashicorp"
	if v := os.Getenv("TF_ACC_PROVIDER_NAMESPACE"); v != "" {
		namespace = strings.TrimSuffix(v, "/")
	}
	return fmt.Sprintf(`
terraform {
  required_providers {
    betterado = {
      source = %q
    }
  }
}
`, host+"/"+namespace+"/betterado")
}

// build06AccLazyConfig returns a ConfigFile function for a step whose configuration depends on an
// ID that only exists once an earlier step has run (a run, a pull request). The framework asks for
// the file while it validates the test case, before any step has run, so until render returns
// something the file is an empty placeholder.
func build06AccLazyConfig(t *testing.T, render func() string) func(config.TestStepConfigRequest) string {
	t.Helper()
	dir := t.TempDir()
	placeholder := dir + "/placeholder.tf"
	if err := os.WriteFile(placeholder, []byte("\n"), 0o600); err != nil {
		t.Fatalf("writing the placeholder configuration: %v", err)
	}
	calls := 0
	return func(_ config.TestStepConfigRequest) string {
		content := render()
		if content == "" {
			return placeholder
		}
		calls++
		path := fmt.Sprintf("%s/step-%d.tf", dir, calls)
		if err := os.WriteFile(path, []byte(build06AccProviderBlock()+content), 0o600); err != nil {
			t.Fatalf("writing the step configuration: %v", err)
		}
		return path
	}
}

// build06AccStateAttr reads one attribute of a resource from the state.
func build06AccStateAttr(s *terraform.State, node, attr string) (string, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return "", fmt.Errorf("%s not found in the state", node)
	}
	v := res.Primary.Attributes[attr]
	if v == "" {
		return "", fmt.Errorf("%s has no %s in the state", node, attr)
	}
	return v, nil
}

// build06AccCheckRepoGone fails when a repository the test created is still there.
func build06AccCheckRepoGone(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("building the ADO client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_git_repository" {
			continue
		}
		repoID := res.Primary.ID
		project := res.Primary.Attributes["project_id"]
		err := testutils.EventuallyGone(func() error {
			repo, err := clients.GitReposClient.GetRepository(context.Background(), git.GetRepositoryArgs{
				RepositoryId: converter.String(repoID), Project: converter.String(project),
			})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("looking up repository %s: %w", repoID, err)
			}
			if repo != nil && repo.Id != nil {
				return fmt.Errorf("repository %s still exists", repoID)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// build06AccCheckPipelineGone fails when a pipeline (a build definition) the test created is still there.
func build06AccCheckPipelineGone(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("building the ADO client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_pipeline" {
			continue
		}
		var id int
		if _, err := fmt.Sscanf(res.Primary.ID, "%d", &id); err != nil {
			return fmt.Errorf("parsing the pipeline ID %q: %w", res.Primary.ID, err)
		}
		project := res.Primary.Attributes["project_id"]
		err := testutils.EventuallyGone(func() error {
			def, err := clients.BuildClient.GetDefinition(context.Background(), build.GetDefinitionArgs{
				Project: converter.String(project), DefinitionId: converter.Int(id),
			})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("looking up pipeline %d: %w", id, err)
			}
			if def != nil && def.Id != nil {
				return fmt.Errorf("pipeline %d still exists", id)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// build06AccRun is a run of a test's own pipeline, with the tag and the property the test put on it.
type build06AccRun struct {
	ProjectID string
	BuildID   int
	Tag       string
	PropName  string
	PropValue string
}

// build06AccQueueRun is a TestCheckFunc that runs the pipeline betterado_pipeline.test, puts a tag
// and a text property on the run, waits for the run to complete and records it in run. The run,
// its tag and its property are removed with the pipeline when the test destroys it.
func build06AccQueueRun(run *build06AccRun) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		pipelineIDText, err := build06AccStateAttr(s, "betterado_pipeline.test", "id")
		if err != nil {
			return err
		}
		project, err := build06AccStateAttr(s, "betterado_pipeline.test", "project_id")
		if err != nil {
			return err
		}
		var pipelineID int
		if _, err := fmt.Sscanf(pipelineIDText, "%d", &pipelineID); err != nil {
			return fmt.Errorf("parsing the pipeline ID %q: %w", pipelineIDText, err)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the ADO client: %w", err)
		}

		started, err := clients.PipelinesClient.RunPipeline(context.Background(), adoPipelines.RunPipelineArgs{
			Project: &project, PipelineId: &pipelineID, RunParameters: &adoPipelines.RunPipelineParameters{},
		})
		if err != nil {
			return fmt.Errorf("running the pipeline: %w", err)
		}
		if started == nil || started.Id == nil {
			return fmt.Errorf("running the pipeline returned no run")
		}
		buildID := *started.Id

		if _, err := clients.BuildClient.AddBuildTag(context.Background(), build.AddBuildTagArgs{
			Project: &project, BuildId: &buildID, Tag: &run.Tag,
		}); err != nil {
			return fmt.Errorf("tagging run %d: %w", buildID, err)
		}
		add := webapi.OperationValues.Add
		if _, err := clients.BuildClient.UpdateBuildProperties(context.Background(), build.UpdateBuildPropertiesArgs{
			Project: &project, BuildId: &buildID,
			Document: &[]webapi.JsonPatchOperation{{Op: &add, Path: converter.String("/" + run.PropName), Value: run.PropValue}},
		}); err != nil {
			return fmt.Errorf("setting property %s on run %d: %w", run.PropName, buildID, err)
		}

		deadline := time.Now().Add(build06AccRunWait)
		for time.Now().Before(deadline) {
			b, err := clients.BuildClient.GetBuild(context.Background(), build.GetBuildArgs{Project: &project, BuildId: &buildID})
			if err == nil && b != nil && b.Status != nil && *b.Status == build.BuildStatusValues.Completed {
				break
			}
			time.Sleep(build06AccRunPoll)
		}

		run.ProjectID = project
		run.BuildID = buildID
		return nil
	}
}

// build06AccPullRequest is a pull request a test opened on its own repository.
type build06AccPullRequest struct {
	RepositoryID string
	ID           string
	Title        string
}

// build06AccOpenPullRequest is a TestCheckFunc that commits a file to the test's branch and opens
// a pull request from that branch to the repository's default branch. The pull request is removed
// with the repository when the test destroys it.
func build06AccOpenPullRequest(pr *build06AccPullRequest) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		repoID, err := build06AccStateAttr(s, "betterado_git_repository.test", "id")
		if err != nil {
			return err
		}
		project, err := build06AccStateAttr(s, "betterado_git_repository.test", "project_id")
		if err != nil {
			return err
		}
		defaultBranch, err := build06AccStateAttr(s, "betterado_git_repository.test", "default_branch")
		if err != nil {
			return err
		}
		branch, err := build06AccStateAttr(s, "betterado_git_repository_branch.test", "name")
		if err != nil {
			return err
		}
		tip, err := build06AccStateAttr(s, "betterado_git_repository_branch.test", "last_commit_id")
		if err != nil {
			return err
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the ADO client: %w", err)
		}

		branchRef := "refs/heads/" + branch
		push, err := clients.GitReposClient.CreatePush(context.Background(), git.CreatePushArgs{
			RepositoryId: &repoID, Project: &project,
			Push: &git.GitPush{
				RefUpdates: &[]git.GitRefUpdate{{Name: &branchRef, OldObjectId: &tip}},
				Commits: &[]git.GitCommitRef{{
					Comment: converter.String("build06 acceptance test"),
					Changes: &[]interface{}{map[string]interface{}{
						"changeType": "add",
						"item":       map[string]string{"path": "/build06.txt"},
						"newContent": map[string]string{"content": "build06", "contentType": "rawText"},
					}},
				}},
			},
		})
		if err != nil {
			return fmt.Errorf("committing to %s: %w", branchRef, err)
		}
		if push == nil {
			return fmt.Errorf("committing to %s returned no push", branchRef)
		}

		pr.Title = "build06 " + branch
		created, err := clients.GitReposClient.CreatePullRequest(context.Background(), git.CreatePullRequestArgs{
			RepositoryId: &repoID, Project: &project,
			GitPullRequestToCreate: &git.GitPullRequest{
				Title: &pr.Title, SourceRefName: &branchRef, TargetRefName: &defaultBranch,
			},
		})
		if err != nil {
			return fmt.Errorf("opening the pull request: %w", err)
		}
		if created == nil || created.PullRequestId == nil {
			return fmt.Errorf("opening the pull request returned no pull request")
		}
		pr.RepositoryID = repoID
		pr.ID = fmt.Sprintf("%d", *created.PullRequestId)
		return nil
	}
}

// build06AccEvidence returns a TestCheckFunc that captures one live GET of the build area's route
// under the shared project, for the data source evidence.
func build06AccEvidence(label, route string, fetch func() (interface{}, error)) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		got, err := fetch()
		if err != nil {
			return fmt.Errorf("reading %s back from the API: %w", route, err)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence(label, fmt.Sprintf("%s/%s/%s", orgURL, SharedFixtureProjectName, route), got)
		return nil
	}
}
