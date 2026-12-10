//go:build (all || data_source_pipeline) && !exclude_data_source_pipeline

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const (
	pipelineRunDetailsRunTimeout = 6 * time.Minute
	pipelineRunDetailsPollEvery  = 10 * time.Second
	pipelineRunDetailsTag        = "p129-run-tag"
)

// TestAccDataPipelineRunDetails reads a completed run that was queued with
// template parameters and variables, against a pipeline that extends and includes
// templates, declares a container resource and consumes another pipeline. It
// asserts the run fields that the base data source test does not cover.
//
// Runs cannot be created by a resource, so step 1 applies the pipelines and queues
// the runs from its Check; steps 2 and 3 read the run through a ConfigFile written
// by that Check.
func TestAccDataPipelineRunDetails(t *testing.T) {
	name := testutils.GenerateResourceName()

	placeholder, err := os.CreateTemp("", "betterado_pipeline_run_details_placeholder_*.tf")
	if err != nil {
		t.Fatalf("failed to create placeholder config file: %v", err)
	}
	placeholder.Close()

	var (
		configFilePath = placeholder.Name()
		runIDStr       string
		pipelineIDStr  string
		upIDStr        string
	)
	configFile := func(_ config.TestStepConfigRequest) string { return configFilePath }

	node := "data.betterado_pipeline_run.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             pipelineRunDetailsCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclPipelineRunDetailsPipelines(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("betterado_build_definition.test", "id"),
					pipelineRunDetailsQueue(name, &pipelineIDStr, &upIDStr, &runIDStr, &configFilePath),
				),
			},
			{
				ConfigFile: configFile,
				Check: resource.ComposeTestCheckFunc(
					pipelineRunDetailsEvidence(node, &pipelineIDStr, &runIDStr),
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "state", "completed"),
					resource.TestCheckResourceAttr(node, "pipeline_name", name),
					resource.TestCheckResourceAttr(node, "pipeline_folder", `\tf-acc-run`),
					resource.TestCheckResourceAttr(node, "pipeline_revision", "1"),
					resource.TestCheckResourceAttrSet(node, "web_url"),
					resource.TestCheckResourceAttrSet(node, "pipeline_web_url"),
					resource.TestCheckResourceAttr(node, "final_yaml", ""),
					resource.TestCheckResourceAttr(node, "tags.#", "1"),
					resource.TestCheckResourceAttr(node, "tags.0", pipelineRunDetailsTag),
					resource.TestCheckResourceAttr(node, "template_parameters.%", "1"),
					resource.TestCheckResourceAttr(node, "template_parameters.env", "prod"),
					// The service omits a secret variable from the run, so only queueVar is read back.
					resource.TestCheckResourceAttr(node, "variables.%", "1"),
					resource.TestCheckResourceAttr(node, "variables.queueVar.value", "queued"),
					resource.TestCheckResourceAttr(node, "variables.queueVar.is_secret", "false"),
					resource.TestCheckResourceAttr(node, "resources_repositories.self.ref_name", "refs/heads/main"),
					resource.TestCheckResourceAttr(node, "resources_repositories.self.repository_type", "azureReposGit"),
					resource.TestCheckResourceAttrSet(node, "resources_repositories.self.version"),
					resource.TestCheckResourceAttrSet(node, "resources_repositories.self.repository_id"),
					resource.TestCheckResourceAttrSet(node, "resources_repositories.self.repository_full_name"),
					resource.TestCheckResourceAttr(node, "resources_containers.cache.image", "ubuntu:22.04"),
					resource.TestCheckResourceAttr(node, "resources_containers.cache.options", "--cpus 1"),
					resource.TestCheckResourceAttr(node, "resources_pipelines.upstream.pipeline_name", name+"-up"),
					resource.TestCheckResourceAttrSet(node, "resources_pipelines.upstream.pipeline_id"),
					resource.TestCheckResourceAttrSet(node, "resources_pipelines.upstream.version"),
					resource.TestCheckResourceAttr(node, "resources_builds.%", "0"),
					resource.TestCheckResourceAttrSet(node, "yaml_details.expanded_yaml_url"),
					resource.TestCheckResourceAttr(node, "yaml_details.root_yaml_file.yaml_file", name+".yml"),
					resource.TestCheckResourceAttr(node, "yaml_details.root_yaml_file.repo_alias", "self"),
					resource.TestCheckResourceAttr(node, "yaml_details.extended_templates.#", "1"),
					resource.TestCheckResourceAttr(node, "yaml_details.extended_templates.0.yaml_file", name+"-base.yml"),
					resource.TestCheckResourceAttr(node, "yaml_details.included_templates.#", "1"),
					resource.TestCheckResourceAttr(node, "yaml_details.included_templates.0.yaml_file", name+"-steps.yml"),
				),
			},
			{
				ConfigFile:         configFile,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func pipelineRunDetailsProviderSource() string {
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

// pipelineRunDetailsFile renders a betterado_git_repository_file committed to the
// shared repository. The commits are chained with depends_on so they never race
// on the branch tip.
func pipelineRunDetailsFile(label, path, content, dependsOn string) string {
	deps := ""
	if dependsOn != "" {
		deps = fmt.Sprintf("\n  depends_on = [%s]", dependsOn)
	}
	return fmt.Sprintf(`
resource "betterado_git_repository_file" %[1]q {
  repository_id       = data.betterado_git_repository.test.id
  file                = %[2]q
  branch              = "refs/heads/main"
  commit_message      = "test-acc %[2]s"
  overwrite_on_create = true
  content             = <<-EOT
%[3]s
EOT%[4]s
}
`, label, path, content, deps)
}

func hclPipelineRunDetailsPipelines(name string) string {
	upYaml := "trigger: none\npool:\n  vmImage: ubuntu-latest\nsteps:\n- checkout: none\n- script: echo upstream\n"
	stepsYaml := "steps:\n- checkout: none\n- script: echo steps\n"
	baseYaml := "parameters:\n- name: env\n  type: string\n  default: dev\njobs:\n- job: j\n  steps:\n  - template: " + name + "-steps.yml\n"
	mainYaml := fmt.Sprintf("trigger: none\npool:\n  vmImage: ubuntu-latest\nparameters:\n- name: env\n  type: string\n  default: dev\n"+
		"resources:\n  containers:\n  - container: cache\n    image: ubuntu:22.04\n    options: --cpus 1\n"+
		"  pipelines:\n  - pipeline: upstream\n    source: %s-up\nextends:\n  template: %s-base.yml\n  parameters:\n    env: $${{ parameters.env }}\n", name, name)

	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q
}
%[2]s
%[3]s
%[4]s
%[5]s

resource "betterado_pipeline" "up" {
  project_id         = data.betterado_project.test.id
  name               = "%[6]s-up"
  folder             = "\\tf-acc-run"
  configuration_type = "yaml"
  repo_id            = data.betterado_git_repository.test.id
  yaml_path          = "/%[6]s-up.yml"
  depends_on         = [betterado_git_repository_file.main]
}

resource "betterado_build_definition" "test" {
  project_id = data.betterado_project.test.id
  name       = %[6]q
  path       = "\\tf-acc-run"

  repository {
    repo_type   = "TfsGit"
    repo_id     = data.betterado_git_repository.test.id
    branch_name = "refs/heads/main"
    yml_path    = "%[6]s.yml"
  }

  variable {
    name           = "queueVar"
    value          = "default"
    allow_override = true
  }

  variable {
    name           = "secretVar"
    secret_value   = "default-secret"
    is_secret      = true
    allow_override = true
  }

  depends_on = [betterado_git_repository_file.main, betterado_pipeline.up]
}
`, SharedFixtureProjectName,
		pipelineRunDetailsFile("up", name+"-up.yml", upYaml, ""),
		pipelineRunDetailsFile("steps", name+"-steps.yml", stepsYaml, "betterado_git_repository_file.up"),
		pipelineRunDetailsFile("base", name+"-base.yml", baseYaml, "betterado_git_repository_file.steps"),
		pipelineRunDetailsFile("main", name+".yml", mainYaml, "betterado_git_repository_file.base"),
		name)
}

func pipelineRunDetailsDataContent(pipelinesHCL, pid, rid string) string {
	return fmt.Sprintf(`
terraform {
  required_providers {
    betterado = {
      source = %[1]q
    }
  }
}
%[2]s

data "betterado_pipeline_run" "test" {
  project_id  = data.betterado_project.test.id
  pipeline_id = %[3]s
  run_id      = %[4]s
}
`, pipelineRunDetailsProviderSource(), pipelinesHCL, pid, rid)
}

// pipelineRunDetailsWait polls a run until it is completed.
func pipelineRunDetailsWait(clients *client.AggregatedClient, project string, pipelineID, runID int) error {
	deadline := time.Now().Add(pipelineRunDetailsRunTimeout)
	for time.Now().Before(deadline) {
		time.Sleep(pipelineRunDetailsPollEvery)
		r, err := clients.PipelinesClient.GetRun(context.Background(), adoPipelines.GetRunArgs{Project: &project, PipelineId: &pipelineID, RunId: &runID})
		if err != nil {
			continue // transient, keep polling
		}
		if r != nil && r.State != nil && *r.State == adoPipelines.RunStateValues.Completed {
			return nil
		}
	}
	return fmt.Errorf("run %d of pipeline %d did not complete within %s", runID, pipelineID, pipelineRunDetailsRunTimeout)
}

// pipelineRunDetailsQueue queues the upstream run, waits, queues the main run with
// template parameters and variables, waits, tags it, then writes the config for the
// read steps.
func pipelineRunDetailsQueue(name string, pipelineIDStr, upIDStr, runIDStr, configFilePath *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		mainRes, ok := s.RootModule().Resources["betterado_build_definition.test"]
		if !ok {
			return fmt.Errorf("betterado_pipeline.test not found in state")
		}
		upRes, ok := s.RootModule().Resources["betterado_pipeline.up"]
		if !ok {
			return fmt.Errorf("betterado_pipeline.up not found in state")
		}
		projectID := mainRes.Primary.Attributes["project_id"]
		mainID, err := strconv.Atoi(mainRes.Primary.ID)
		if err != nil {
			return fmt.Errorf("pipeline ID %q: %v", mainRes.Primary.ID, err)
		}
		upID, err := strconv.Atoi(upRes.Primary.ID)
		if err != nil {
			return fmt.Errorf("pipeline ID %q: %v", upRes.Primary.ID, err)
		}

		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %v", err)
		}

		upRun, err := clients.PipelinesClient.RunPipeline(context.Background(), adoPipelines.RunPipelineArgs{
			Project: &projectID, PipelineId: &upID, RunParameters: &adoPipelines.RunPipelineParameters{},
		})
		if err != nil || upRun == nil || upRun.Id == nil {
			return fmt.Errorf("queue upstream run: %v", err)
		}
		if err := pipelineRunDetailsWait(clients, projectID, upID, *upRun.Id); err != nil {
			return err
		}

		secret := true
		plain := "queued"
		secretValue := "not-a-real-secret"
		run, err := clients.PipelinesClient.RunPipeline(context.Background(), adoPipelines.RunPipelineArgs{
			Project:    &projectID,
			PipelineId: &mainID,
			RunParameters: &adoPipelines.RunPipelineParameters{
				TemplateParameters: &map[string]string{"env": "prod"},
				Variables: &map[string]adoPipelines.Variable{
					"queueVar":  {Value: &plain},
					"secretVar": {Value: &secretValue, IsSecret: &secret},
				},
			},
		})
		if err != nil || run == nil || run.Id == nil {
			return fmt.Errorf("queue run: %v", err)
		}
		if err := pipelineRunDetailsWait(clients, projectID, mainID, *run.Id); err != nil {
			return err
		}

		tag := pipelineRunDetailsTag
		if _, err := clients.BuildClient.AddBuildTag(context.Background(), build.AddBuildTagArgs{Project: &projectID, BuildId: run.Id, Tag: &tag}); err != nil {
			return fmt.Errorf("tag run %d: %v", *run.Id, err)
		}

		*pipelineIDStr = mainRes.Primary.ID
		*upIDStr = upRes.Primary.ID
		*runIDStr = strconv.Itoa(*run.Id)

		f, err := os.CreateTemp("", "betterado_pipeline_run_details_*.tf")
		if err != nil {
			return fmt.Errorf("create config file: %v", err)
		}
		defer f.Close()
		if _, err := fmt.Fprint(f, pipelineRunDetailsDataContent(hclPipelineRunDetailsPipelines(name), *pipelineIDStr, *runIDStr)); err != nil {
			return fmt.Errorf("write config file: %v", err)
		}
		*configFilePath = f.Name()
		return nil
	}
}

func pipelineRunDetailsEvidence(tfNode string, pipelineIDStr, runIDStr *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		pipelineID, err := strconv.Atoi(*pipelineIDStr)
		if err != nil {
			return err
		}
		runID, err := strconv.Atoi(*runIDStr)
		if err != nil {
			return err
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		r, err := clients.PipelinesClient.GetRun(context.Background(), adoPipelines.GetRunArgs{Project: &projectID, PipelineId: &pipelineID, RunId: &runID})
		if err != nil {
			return fmt.Errorf("read run for evidence: %v", err)
		}
		url := fmt.Sprintf("%s/%s/_apis/pipelines/%d/runs/%d?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, pipelineID, runID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-pipeline-run", url, r)
		return nil
	}
}

// pipelineRunDetailsCheckDestroyed asserts both pipelines are gone after destroy.
func pipelineRunDetailsCheckDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("build client: %v", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_pipeline" && res.Type != "betterado_build_definition" {
			continue
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("pipeline ID %q: %v", res.Primary.ID, err)
		}
		project := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			_, err := clients.PipelinesClient.GetPipeline(context.Background(), adoPipelines.GetPipelineArgs{Project: &project, PipelineId: &id})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("reading pipeline %d after destroy: %v", id, err)
			}
			return fmt.Errorf("pipeline %d still exists after destroy", id)
		}); err != nil {
			return err
		}
	}
	return nil
}
