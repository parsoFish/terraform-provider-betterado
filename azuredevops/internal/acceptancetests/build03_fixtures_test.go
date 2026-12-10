//go:build all || data_build_artifacts || data_build_changes || data_build_definition_template || data_build_retention_lease || data_build_retention_settings || resource_build_definition_template || resource_build_retention_lease || resource_build_retention_settings

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// build03AccFixtureEnabled skips the test unless the acceptance tests are enabled, and checks the
// live credentials. Call it before any API access made outside resource.Test.
func build03AccFixtureEnabled(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	testutils.PreCheck(t, nil)
}

// build03AccRun is a completed run of a pipeline a test created.
type build03AccRun struct {
	BuildID      int
	BuildIDText  string // BuildID as text, for the attribute checks that take a pointer
	DefinitionID int
	Result       string // the run's result (succeeded, failed, ...)
}

// build03AccRunTimeout bounds how long a test waits for the first run of its pipeline to complete.
const build03AccRunTimeout = 10 * time.Minute

// build03AccRunHCL declares the shared fixture project, its repository, and a pipeline that
// queues a run when it is created. varName names a number variable (default 0) the later steps
// of the test use for the ID of that run: build03AccAwaitRun sets it from the environment.
func build03AccRunHCL(pipelineName, varName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

data "betterado_git_repository" "fixture" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
}

variable "%[3]s" {
  type    = number
  default = 0
}

resource "betterado_build_definition" "run" {
  project_id     = data.betterado_project.fixture.id
  name           = %[2]q
  skip_first_run = false

  repository {
    repo_type   = "TfsGit"
    repo_id     = data.betterado_git_repository.fixture.id
    branch_name = "refs/heads/main"
    yml_path    = "azure-pipelines.yml"
  }
}
`, SharedFixtureProjectName, pipelineName, varName)
}

// build03AccAwaitRun waits until the pipeline the first step created has a completed run, then
// exports its ID to the Terraform variable varName (through TF_VAR_<varName>, which the later steps
// read) and stores the run in *run. Terraform cannot queue a run and name it in one apply, and a
// test may only write through Terraform, so the run comes from the pipeline's first-run switch.
func build03AccAwaitRun(t *testing.T, varName string, run *build03AccRun) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		defIDText, err := build03AccAttr(s, "betterado_build_definition.run", "id")
		if err != nil {
			return err
		}
		defID, err := strconv.Atoi(defIDText)
		if err != nil {
			return fmt.Errorf("pipeline id %q is not a number", defIDText)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		status := build.BuildStatusValues.Completed
		deadline := time.Now().Add(build03AccRunTimeout)
		for {
			got, listErr := clients.BuildClient.GetBuilds(context.Background(), build.GetBuildsArgs{
				Project:      converter.String(SharedFixtureProjectName),
				Definitions:  &[]int{defID},
				StatusFilter: &status,
				Top:          converter.Int(1),
			})
			if listErr != nil {
				return fmt.Errorf("listing the runs of pipeline %d: %w", defID, listErr)
			}
			if len(got.Value) > 0 && got.Value[0].Id != nil {
				*run = build03AccRun{BuildID: *got.Value[0].Id, BuildIDText: strconv.Itoa(*got.Value[0].Id), DefinitionID: defID}
				if got.Value[0].Result != nil {
					run.Result = string(*got.Value[0].Result)
				}
				break
			}
			if !time.Now().Before(deadline) {
				return fmt.Errorf("pipeline %d had no completed run after %s", defID, build03AccRunTimeout)
			}
			time.Sleep(10 * time.Second)
		}
		envName := "TF_VAR_" + varName
		if err := os.Setenv(envName, strconv.Itoa(run.BuildID)); err != nil {
			return fmt.Errorf("setting %s: %w", envName, err)
		}
		t.Cleanup(func() { _ = os.Unsetenv(envName) })
		return nil
	}
}

// checkBuild03AccPipelinesDestroyed asserts the pipeline of the run fixture, and with it the run, is gone.
func checkBuild03AccPipelinesDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return err
	}
	for address, res := range s.RootModule().Resources {
		if strings.HasPrefix(address, "data.") {
			continue
		}
		if res.Type == "betterado_git_repository" {
			if err := checkBuild03AccRepositoryDestroyed(clients, res.Primary.ID, res.Primary.Attributes["project_id"]); err != nil {
				return err
			}
			continue
		}
		if res.Type != "betterado_build_definition" {
			continue
		}
		defID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("pipeline id %q is not a number", res.Primary.ID)
		}
		project := res.Primary.Attributes["project_id"]
		err = testutils.EventuallyGone(func() error {
			_, getErr := clients.BuildClient.GetDefinition(context.Background(), build.GetDefinitionArgs{
				Project:      &project,
				DefinitionId: &defID,
			})
			if getErr == nil {
				return fmt.Errorf("pipeline %d still exists", defID)
			}
			if utils.ResponseWasNotFound(getErr) {
				return nil
			}
			return getErr
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// build03AccProjectHCL declares the shared fixture project as a data source named `fixture`.
func build03AccProjectHCL() string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %q
}
`, SharedFixtureProjectName)
}

// build03AccAttr reads one attribute of a resource or data source node in state.
func build03AccAttr(s *terraform.State, node, attr string) (string, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return "", fmt.Errorf("resource %s not found in state", node)
	}
	return res.Primary.Attributes[attr], nil
}

// build03AccOrgURL is the organisation URL without a trailing slash, for evidence URLs.
func build03AccOrgURL() string {
	return strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
}

// build03AccPublishYAML is a pipeline that publishes one artifact (named build03AccArtifactName). It
// needs no sources, so it skips the checkout (`checkout: none`): the standing project's build identity
// cannot read repositories (TF401019) and a checkout would fail the run. The artifact is a file the job
// writes itself.
const build03AccPublishYAML = `pool:
  vmImage: ubuntu-latest

steps:
  - checkout: none
  - script: |
      mkdir -p $(Build.ArtifactStagingDirectory)
      echo betterado > $(Build.ArtifactStagingDirectory)/note.txt
    displayName: Write the artifact
  - publish: $(Build.ArtifactStagingDirectory)
    artifact: ` + build03AccArtifactName + `
`

// build03AccArtifactName is the artifact build03AccPublishYAML publishes.
const build03AccArtifactName = "drop"

// build03AccRepoRunHCL declares the shared fixture project, a repository of the test's own that
// holds build03AccPublishYAML, and a pipeline on it that queues a run when it is created. With
// secondFile the repository also gets a second commit, which the pipeline's CI trigger runs
// again. varName and varName+"_to" are number variables (default 0) the later steps use for the
// IDs of the first and the second run: build03AccAwaitRun and build03AccAwaitSecondRun set them
// from the environment.
func build03AccRepoRunHCL(repoName, pipelineName, varName string, secondFile bool) string {
	hcl := fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

variable "%[4]s" {
  type    = number
  default = 0
}

variable "%[4]s_to" {
  type    = number
  default = 0
}

resource "betterado_git_repository" "run" {
  project_id = data.betterado_project.fixture.id
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_file" "pipeline" {
  repository_id = betterado_git_repository.run.id
  branch        = "refs/heads/master"
  file          = "azure-pipelines.yml"
  content       = %[5]q
}

resource "betterado_build_definition" "run" {
  project_id     = data.betterado_project.fixture.id
  name           = %[3]q
  skip_first_run = false

  ci_trigger {
    use_yaml = true
  }

  repository {
    repo_type   = "TfsGit"
    repo_id     = betterado_git_repository.run.id
    branch_name = "refs/heads/master"
    yml_path    = "azure-pipelines.yml"
  }

  depends_on = [betterado_git_repository_file.pipeline]
}
`, SharedFixtureProjectName, repoName, pipelineName, varName, build03AccPublishYAML)
	if secondFile {
		hcl += `
resource "betterado_git_repository_file" "second" {
  repository_id = betterado_git_repository.run.id
  branch        = "refs/heads/master"
  file          = "second.txt"
  content       = "second commit"

  depends_on = [betterado_build_definition.run]
}
`
	}
	return hcl
}

// build03AccAwaitSecondRun waits until the pipeline has a completed run other than first, then
// exports its ID as TF_VAR_<varName>_to and stores it in *second.
func build03AccAwaitSecondRun(t *testing.T, varName string, first, second *build03AccRun) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		status := build.BuildStatusValues.Completed
		deadline := time.Now().Add(build03AccRunTimeout)
		for {
			got, listErr := clients.BuildClient.GetBuilds(context.Background(), build.GetBuildsArgs{
				Project:      converter.String(SharedFixtureProjectName),
				Definitions:  &[]int{first.DefinitionID},
				StatusFilter: &status,
			})
			if listErr != nil {
				return fmt.Errorf("listing the runs of pipeline %d: %w", first.DefinitionID, listErr)
			}
			for _, b := range got.Value {
				if b.Id != nil && *b.Id > first.BuildID {
					result := ""
					if b.Result != nil {
						result = string(*b.Result)
					}
					*second = build03AccRun{BuildID: *b.Id, BuildIDText: strconv.Itoa(*b.Id), DefinitionID: first.DefinitionID, Result: result}
					envName := "TF_VAR_" + varName + "_to"
					if err := os.Setenv(envName, strconv.Itoa(second.BuildID)); err != nil {
						return fmt.Errorf("setting %s: %w", envName, err)
					}
					t.Cleanup(func() { _ = os.Unsetenv(envName) })
					return nil
				}
			}
			if !time.Now().Before(deadline) {
				return fmt.Errorf("pipeline %d had no second completed run after %s", first.DefinitionID, build03AccRunTimeout)
			}
			time.Sleep(10 * time.Second)
		}
	}
}

// checkBuild03AccRunSucceeded fails unless the run completed with result succeeded.
func checkBuild03AccRunSucceeded(run *build03AccRun) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if run.Result != string(build.BuildResultValues.Succeeded) {
			return fmt.Errorf("run %d of pipeline %d finished %q, want %q", run.BuildID, run.DefinitionID, run.Result, build.BuildResultValues.Succeeded)
		}
		return nil
	}
}

// checkBuild03AccRepositoryDestroyed asserts a repository the test created is gone.
func checkBuild03AccRepositoryDestroyed(clients *client.AggregatedClient, repoID, project string) error {
	return testutils.EventuallyGone(func() error {
		_, err := clients.GitReposClient.GetRepository(context.Background(), git.GetRepositoryArgs{
			RepositoryId: &repoID,
			Project:      &project,
		})
		if err == nil {
			return fmt.Errorf("repository %s still exists", repoID)
		}
		if utils.ResponseWasNotFound(err) {
			return nil
		}
		return err
	})
}
