//go:build all || data_pipeline_run_logs || data_pipeline_run_log || data_pipeline_run_artifact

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
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	// pipelineRunFixtureArtifactName is the artifact the fixture pipeline publishes.
	pipelineRunFixtureArtifactName = "drop"
	// pipelineRunFixtureTimeout bounds the wait for the queued run to complete.
	pipelineRunFixtureTimeout = 8 * time.Minute
	// pipelineRunFixturePollInterval is the pause between reads of the run while it completes.
	pipelineRunFixturePollInterval = 10 * time.Second
	// pipelineRunFixtureYAML publishes one artifact so the run has a log and a named artifact. It needs no
	// sources, so it skips the checkout: the standing project's build identity cannot read repositories (TF401019).
	pipelineRunFixtureYAML = `trigger: none
pool:
  vmImage: ubuntu-latest
steps:
  - checkout: none
  - script: |
      mkdir -p $(Build.ArtifactStagingDirectory)
      echo betterado > $(Build.ArtifactStagingDirectory)/note.txt
    displayName: Write the artifact
  - publish: $(Build.ArtifactStagingDirectory)
    artifact: drop
`
)

// pipelineRunFixture is what the first step of a run test learns and the later steps read: the queued run
// and the file that carries the configuration of the later steps. No resource creates a run, so the run is
// queued through the SDK, as the service has no other way, and it stays in the service: runs are immutable.
type pipelineRunFixture struct {
	projectID  string
	pipelineID int
	runID      int
	logIDs     []int
	configFile string
}

// pipelineRunFixtureResourcesHCL is a repository holding the pipeline YAML, and the pipeline over it, in
// the shared fixture project.
func pipelineRunFixtureResourcesHCL(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_file" "yaml" {
  repository_id = betterado_git_repository.test.id
  branch        = "refs/heads/master"
  file          = "azure-pipelines.yml"
  content       = %[3]q
}

resource "betterado_pipeline" "test" {
  project_id         = data.betterado_project.test.id
  name               = %[2]q
  configuration_type = "yaml"
  repo_id            = betterado_git_repository.test.id
  yaml_path          = "/azure-pipelines.yml"
  depends_on         = [betterado_git_repository_file.yaml]
}
`, SharedFixtureProjectName, name, pipelineRunFixtureYAML)
}

// pipelineRunFixtureProviderSource is the provider source address the test framework injects into steps
// that use Config, which a step that uses ConfigFile must state itself.
func pipelineRunFixtureProviderSource() string {
	host := "registry.terraform.io"
	if v := os.Getenv("TF_ACC_PROVIDER_HOST"); v != "" {
		host = strings.TrimSuffix(v, "/")
	}
	namespace := "hashicorp"
	if v := os.Getenv("TF_ACC_PROVIDER_NAMESPACE"); v != "" {
		namespace = strings.TrimSuffix(v, "/")
	}
	return host + "/" + namespace + "/betterado"
}

// pipelineRunFixtureTest runs the fixture: step 1 builds the repository and pipeline, queues a run and waits
// for it; step 2 applies dataHCL (a function of the run, given the pipeline ID, run ID and a log ID) and
// runs the checks; step 3 is the idempotency plan. requireSucceeded makes a run that does not succeed a
// failure of the fixture (an artifact exists only when the run got as far as publishing it).
func pipelineRunFixtureTest(t *testing.T, requireSucceeded bool, dataHCL func(pipelineID, runID, logID string) string, checks func(fixture *pipelineRunFixture) resource.TestCheckFunc) {
	t.Helper()
	name := testutils.GenerateResourceName()
	fixture := &pipelineRunFixture{}

	// The framework validates the test case before any step runs, so the path of the file the later steps
	// read must name an existing file from the start; step 1 overwrites that file with the real HCL.
	placeholder, err := os.CreateTemp("", "betterado_pipeline_run_fixture_*.tf")
	if err != nil {
		t.Fatalf("creating the placeholder configuration file: %v", err)
	}
	if err := placeholder.Close(); err != nil {
		t.Fatalf("closing the placeholder configuration file: %v", err)
	}
	fixture.configFile = placeholder.Name()
	t.Cleanup(func() { _ = os.Remove(fixture.configFile) })

	later := func(_ config.TestStepConfigRequest) string { return fixture.configFile }

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: pipelineRunFixtureResourcesHCL(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("betterado_pipeline.test", "id"),
					pipelineRunFixtureQueueAndWait(name, fixture, requireSucceeded, dataHCL),
				),
			},
			{
				ConfigFile: later,
				Check:      checks(fixture),
			},
			{
				ConfigFile:         later,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// pipelineRunFixtureQueueAndWait queues a run of the fixture pipeline, waits for it to complete, notes its
// IDs and the IDs of its logs in the fixture, and writes the configuration of the later steps.
func pipelineRunFixtureQueueAndWait(name string, fixture *pipelineRunFixture, requireSucceeded bool, dataHCL func(pipelineID, runID, logID string) string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources["betterado_pipeline.test"]
		if !ok {
			return fmt.Errorf("betterado_pipeline.test is not in the state")
		}
		fixture.projectID = res.Primary.Attributes["project_id"]
		if _, err := fmt.Sscanf(res.Primary.ID, "%d", &fixture.pipelineID); err != nil {
			return fmt.Errorf("pipeline ID %q is not a number: %w", res.Primary.ID, err)
		}

		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the direct client: %w", err)
		}
		run, err := clients.PipelinesClient.RunPipeline(context.Background(), adoPipelines.RunPipelineArgs{
			Project:       &fixture.projectID,
			PipelineId:    &fixture.pipelineID,
			RunParameters: &adoPipelines.RunPipelineParameters{},
		})
		if err != nil {
			return fmt.Errorf("queueing a run of pipeline %d: %w", fixture.pipelineID, err)
		}
		if run == nil || run.Id == nil {
			return fmt.Errorf("queueing a run of pipeline %d returned no run", fixture.pipelineID)
		}
		fixture.runID = *run.Id

		deadline := time.Now().Add(pipelineRunFixtureTimeout)
		for {
			current, err := clients.PipelinesClient.GetRun(context.Background(), adoPipelines.GetRunArgs{
				Project: &fixture.projectID, PipelineId: &fixture.pipelineID, RunId: &fixture.runID,
			})
			if err != nil {
				return fmt.Errorf("reading run %d of pipeline %d: %w", fixture.runID, fixture.pipelineID, err)
			}
			if current != nil && current.State != nil && *current.State == adoPipelines.RunStateValues.Completed {
				if requireSucceeded && (current.Result == nil || *current.Result != adoPipelines.RunResultValues.Succeeded) {
					return fmt.Errorf("run %d of pipeline %d completed with result %v, not succeeded", fixture.runID, fixture.pipelineID, current.Result)
				}
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("run %d of pipeline %d did not complete within %s", fixture.runID, fixture.pipelineID, pipelineRunFixtureTimeout)
			}
			time.Sleep(pipelineRunFixturePollInterval)
		}

		logs, err := clients.PipelinesClient.ListLogs(context.Background(), adoPipelines.ListLogsArgs{
			Project: &fixture.projectID, PipelineId: &fixture.pipelineID, RunId: &fixture.runID,
		})
		if err != nil {
			return fmt.Errorf("listing the logs of run %d: %w", fixture.runID, err)
		}
		if logs == nil || logs.Logs == nil || len(*logs.Logs) == 0 || (*logs.Logs)[0].Id == nil {
			return fmt.Errorf("run %d of pipeline %d completed with no log", fixture.runID, fixture.pipelineID)
		}
		fixture.logIDs = fixture.logIDs[:0]
		for _, l := range *logs.Logs {
			if l.Id != nil {
				fixture.logIDs = append(fixture.logIDs, *l.Id)
			}
		}

		content := fmt.Sprintf(`
terraform {
  required_providers {
    betterado = {
      source = %q
    }
  }
}
%s
%s
`, pipelineRunFixtureProviderSource(), pipelineRunFixtureResourcesHCL(name),
			dataHCL(res.Primary.ID, fmt.Sprint(fixture.runID), fmt.Sprint(fixture.logIDs[0])))
		f, err := os.CreateTemp("", "betterado_pipeline_run_fixture_*.tf")
		if err != nil {
			return fmt.Errorf("creating the configuration file of the later steps: %w", err)
		}
		if _, err := f.WriteString(content); err != nil {
			_ = f.Close()
			return fmt.Errorf("writing the configuration file of the later steps: %w", err)
		}
		if err := f.Close(); err != nil {
			return fmt.Errorf("closing the configuration file of the later steps: %w", err)
		}
		previous := fixture.configFile
		fixture.configFile = f.Name()
		_ = os.Remove(previous)
		return nil
	}
}
