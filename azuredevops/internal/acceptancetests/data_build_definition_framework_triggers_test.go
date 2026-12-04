//go:build all || resource_build_definition_framework

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccBuildDefinition_Framework_DataSourceTriggers reads a definition with a CI trigger
// override through the data source and compares every attribute with what the resource wrote and
// what the service reports: the trigger settings, the YAML path and the agent specification.
func TestAccBuildDefinition_Framework_DataSourceTriggers(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	res := "betterado_build_definition.ds_triggers"
	ds := "data.betterado_build_definition.ds_triggers"

	config := fmt.Sprintf(`
resource "betterado_build_definition" "ds_triggers" {
  project_id          = %[1]q
  name                = %[2]q
  agent_specification = "ubuntu-latest"

  repository {
    repo_type   = "TfsGit"
    repo_id     = %[3]q
    branch_name = "refs/heads/main"
    yml_path    = "ci/azure-pipelines.yml"
  }

  ci_trigger {
    override {
      batch                            = false
      max_concurrent_builds_per_branch = 2
      branch_filter {
        include = ["refs/heads/main", "refs/heads/release"]
        exclude = ["refs/heads/old"]
      }
      path_filter {
        include = ["src"]
        exclude = ["docs"]
      }
    }
  }
}

data "betterado_build_definition" "ds_triggers" {
  project_id = %[1]q
  name       = betterado_build_definition.ds_triggers.name
}
`, fixture.ProjectID, name, fixture.RepoID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "id", res, "id"),
					// build-308: the YAML path comes from the process.
					resource.TestCheckResourceAttr(ds, "repository.0.yml_path", "ci/azure-pipelines.yml"),
					// build-317..322: the CI trigger settings.
					resource.TestCheckResourceAttr(ds, "ci_trigger.0.use_yaml", "false"),
					resource.TestCheckResourceAttr(ds, "ci_trigger.0.override.0.batch", "false"),
					resource.TestCheckResourceAttr(ds, "ci_trigger.0.override.0.max_concurrent_builds_per_branch", "2"),
					resource.TestCheckResourceAttr(ds, "ci_trigger.0.override.0.branch_filter.0.include.#", "2"),
					resource.TestCheckResourceAttr(ds, "ci_trigger.0.override.0.branch_filter.0.include.0", "refs/heads/main"),
					resource.TestCheckResourceAttr(ds, "ci_trigger.0.override.0.branch_filter.0.exclude.0", "refs/heads/old"),
					resource.TestCheckResourceAttr(ds, "ci_trigger.0.override.0.path_filter.0.include.0", "src"),
					resource.TestCheckResourceAttr(ds, "ci_trigger.0.override.0.path_filter.0.exclude.0", "docs"),
					resource.TestCheckResourceAttrPair(ds, "ci_trigger.0.override.0.polling_job_id", res, "ci_trigger.0.override.0.polling_job_id"),
					resource.TestCheckResourceAttr(ds, "pull_request_trigger.#", "0"),
					resource.TestCheckResourceAttr(ds, "gated_check_in_trigger.#", "0"),
					resource.TestCheckResourceAttr(ds, "jobs.#", "0"),
					// build-105: whatever the service echoes for the agent specification, and nothing else.
					checkBuildDefinitionDataSourceAgentSpecification(ds),
					captureBuildDefinitionFrameworkDSEvidence(ds),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// checkBuildDefinitionDataSourceAgentSpecification compares the data source's agent_specification
// with process.target.agentSpecification.identifier of the service's definition: Azure DevOps
// echoes it for classic designer pipelines and drops it for YAML pipelines, in which case the
// data source reports an empty string.
func checkBuildDefinitionDataSourceAgentSpecification(ds string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[ds]
		if !ok {
			return fmt.Errorf("data source %s not found in state", ds)
		}
		want := ""
		if err := checkBuildDefinitionAPI(ds, func(def *build.BuildDefinition) error {
			if process, ok := def.Process.(map[string]interface{}); ok {
				if target, ok := process["target"].(map[string]interface{}); ok {
					if spec, ok := target["agentSpecification"].(map[string]interface{}); ok {
						want, _ = spec["identifier"].(string)
					}
				}
			}
			return nil
		})(s); err != nil {
			return err
		}
		if got := rs.Primary.Attributes["agent_specification"]; got != want {
			return fmt.Errorf("data source agent_specification = %q, service reports %q", got, want)
		}
		return nil
	}
}

// TestAccBuildDefinition_Framework_DataSourcePullRequestTrigger reads a pull request trigger with
// its overrides and fork settings through the data source. The service accepts the trigger only for
// repositories hosted outside Azure Repos, so it needs a GitHub token and repository.
func TestAccBuildDefinition_Framework_DataSourcePullRequestTrigger(t *testing.T) {
	pat := os.Getenv("AZDO_TEST_GITHUB_PAT")
	repoName := os.Getenv("AZDO_TEST_GITHUB_REPO")
	if pat == "" || repoName == "" {
		t.Skip("AZDO_TEST_GITHUB_PAT / AZDO_TEST_GITHUB_REPO not set (a real GitHub token and an owner/repo it can read)")
	}
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	ds := "data.betterado_build_definition.ds_pr"

	config := fmt.Sprintf(`
resource "betterado_serviceendpoint_github" "gh" {
  project_id            = %[1]q
  service_endpoint_name = %[2]q
  personal_access_token = %[3]q
}

resource "betterado_build_definition" "ds_pr" {
  project_id = %[1]q
  name       = %[2]q

  repository {
    repo_type             = "GitHub"
    repo_id               = %[4]q
    branch_name           = "main"
    yml_path              = "azure-pipelines.yml"
    service_connection_id = betterado_serviceendpoint_github.gh.id
  }

  pull_request_trigger {
    comment_required = "All"
    override {
      auto_cancel = false
      branch_filter {
        include = ["main"]
        exclude = ["old"]
      }
      path_filter {
        include = ["src"]
      }
    }
    forks {
      enabled       = true
      share_secrets = true
    }
  }
}

data "betterado_build_definition" "ds_pr" {
  project_id = %[1]q
  name       = betterado_build_definition.ds_pr.name
}
`, fixture.ProjectID, name, pat, repoName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "pull_request_trigger.0.use_yaml", "false"),
					resource.TestCheckResourceAttr(ds, "pull_request_trigger.0.comment_required", "All"),
					resource.TestCheckResourceAttr(ds, "pull_request_trigger.0.override.0.auto_cancel", "false"),
					resource.TestCheckResourceAttr(ds, "pull_request_trigger.0.override.0.branch_filter.0.include.0", "main"),
					resource.TestCheckResourceAttr(ds, "pull_request_trigger.0.override.0.branch_filter.0.exclude.0", "old"),
					resource.TestCheckResourceAttr(ds, "pull_request_trigger.0.override.0.path_filter.0.include.0", "src"),
					resource.TestCheckResourceAttr(ds, "pull_request_trigger.0.forks.0.enabled", "true"),
					resource.TestCheckResourceAttr(ds, "pull_request_trigger.0.forks.0.share_secrets", "true"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccBuildDefinition_Framework_DataSourceClassicJobs reads the server (agentless) job of a
// classic designer pipeline, and the agent specification the service echoes for one. It skips when
// the organisation does not allow classic build pipelines.
func TestAccBuildDefinition_Framework_DataSourceClassicJobs(t *testing.T) {
	skipUnlessClassicPipelinesAllowed(t)
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	ds := "data.betterado_build_definition.ds_classic"

	config := hclBuildDefinitionClassicJobs(name, fixture, true) + fmt.Sprintf(`
data "betterado_build_definition" "ds_classic" {
  project_id = %[1]q
  name       = betterado_build_definition.classic.name
}
`, fixture.ProjectID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "jobs.#", "2"),
					// An agent job has no server execution options; the agentless one reports its type.
					resource.TestCheckNoResourceAttr(ds, "jobs.0.target.0.server_execution_options_type"),
					resource.TestCheckResourceAttr(ds, "jobs.1.target.0.server_execution_options_type", "Multi-Configuration"),
					resource.TestCheckResourceAttr(ds, "agent_specification", "ubuntu-latest"),
					resource.TestCheckResourceAttr(ds, "repository.0.yml_path", ""),
					// build-166..173: the settings of each job and its dependency.
					resource.TestCheckResourceAttr(ds, "jobs.0.name", "Build"),
					resource.TestCheckResourceAttr(ds, "jobs.0.ref_name", "Job_1"),
					resource.TestCheckResourceAttr(ds, "jobs.0.condition", "succeededOrFailed()"),
					resource.TestCheckResourceAttr(ds, "jobs.0.job_timeout_in_minutes", "60"),
					resource.TestCheckResourceAttr(ds, "jobs.0.job_cancel_timeout_in_minutes", "10"),
					resource.TestCheckResourceAttr(ds, "jobs.0.job_authorization_scope", "project"),
					resource.TestCheckResourceAttr(ds, "jobs.0.dependencies.#", "0"),
					resource.TestCheckResourceAttr(ds, "jobs.1.name", "Gate"),
					resource.TestCheckResourceAttr(ds, "jobs.1.ref_name", "Job_2"),
					resource.TestCheckResourceAttr(ds, "jobs.1.dependencies.#", "1"),
					resource.TestCheckResourceAttr(ds, "jobs.1.dependencies.0.scope", "Job_1"),
					resource.TestCheckResourceAttrPair(ds, "jobs.1.dependencies.0.event", "betterado_build_definition.classic", "jobs.1.dependencies.0.event"),
					resource.TestCheckResourceAttrPair(ds, "jobs.1.condition", "betterado_build_definition.classic", "jobs.1.condition"),
					resource.TestCheckResourceAttrPair(ds, "jobs.1.job_authorization_scope", "betterado_build_definition.classic", "jobs.1.job_authorization_scope"),
					resource.TestCheckResourceAttrPair(ds, "jobs.1.job_timeout_in_minutes", "betterado_build_definition.classic", "jobs.1.job_timeout_in_minutes"),
					// build-174: the variables of a job.
					resource.TestCheckResourceAttr(ds, "jobs.0.variables.Flavour.value", "debug"),
					resource.TestCheckResourceAttr(ds, "jobs.0.variables.Flavour.is_secret", "false"),
					resource.TestCheckResourceAttr(ds, "jobs.1.variables.Matrix.value", "a"),
					// build-175..180: the target of a job.
					resource.TestCheckResourceAttr(ds, "jobs.0.target.0.type", "AgentJob"),
					resource.TestCheckResourceAttr(ds, "jobs.0.target.0.allow_scripts_auth_access_option", "false"),
					resource.TestCheckResourceAttr(ds, "jobs.0.target.0.demands.0", "npm"),
					resource.TestCheckResourceAttr(ds, "jobs.0.target.0.execution_options.0.type", "Multi-Configuration"),
					resource.TestCheckResourceAttr(ds, "jobs.0.target.0.execution_options.0.multipliers", "Flavour"),
					resource.TestCheckResourceAttr(ds, "jobs.0.target.0.execution_options.0.max_concurrency", "2"),
					resource.TestCheckResourceAttr(ds, "jobs.1.target.0.type", "AgentlessJob"),
					resource.TestCheckResourceAttr(ds, "jobs.1.target.0.execution_options.0.type", "Multi-Configuration"),
					resource.TestCheckResourceAttr(ds, "jobs.1.target.0.execution_options.0.multipliers", "Matrix"),
					// build-181..193: the steps of a job.
					resource.TestCheckResourceAttr(ds, "jobs.0.steps.#", "1"),
					resource.TestCheckResourceAttr(ds, "jobs.0.steps.0.display_name", "Say goodbye"),
					resource.TestCheckResourceAttr(ds, "jobs.0.steps.0.task_id", cmdLineTaskID),
					resource.TestCheckResourceAttr(ds, "jobs.0.steps.0.task_version_spec", "2.*"),
					resource.TestCheckResourceAttr(ds, "jobs.0.steps.0.task_definition_type", "task"),
					resource.TestCheckResourceAttr(ds, "jobs.0.steps.0.ref_name", "hello"),
					resource.TestCheckResourceAttr(ds, "jobs.0.steps.0.enabled", "false"),
					resource.TestCheckResourceAttr(ds, "jobs.0.steps.0.always_run", "true"),
					resource.TestCheckResourceAttr(ds, "jobs.0.steps.0.continue_on_error", "true"),
					resource.TestCheckResourceAttr(ds, "jobs.0.steps.0.timeout_in_minutes", "5"),
					resource.TestCheckResourceAttr(ds, "jobs.0.steps.0.retry_count_on_task_failure", "1"),
					resource.TestCheckResourceAttr(ds, "jobs.0.steps.0.environment.GREETING", "hi"),
					resource.TestCheckResourceAttr(ds, "jobs.0.steps.0.inputs.script", "echo goodbye"),
					resource.TestCheckResourceAttrPair(ds, "jobs.0.steps.0.condition", "betterado_build_definition.classic", "jobs.0.steps.0.condition"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccBuildDefinition_Framework_DataSourceGatedCheckIn reads a gated check-in trigger through
// the data source. The trigger exists only for Team Foundation Version Control repositories, so it
// needs a TFVC project and skips without one.
func TestAccBuildDefinition_Framework_DataSourceGatedCheckIn(t *testing.T) {
	projectID := os.Getenv("AZDO_TEST_TFVC_PROJECT_ID")
	repoID := os.Getenv("AZDO_TEST_TFVC_REPO_ID")
	if projectID == "" || repoID == "" {
		t.Skip("AZDO_TEST_TFVC_PROJECT_ID / AZDO_TEST_TFVC_REPO_ID not set (a TFVC project that still allows classic pipelines)")
	}
	name := testutils.GenerateResourceName()
	ds := "data.betterado_build_definition.ds_gated"

	config := fmt.Sprintf(`
resource "betterado_build_definition" "ds_gated" {
  project_id = %[1]q
  name       = %[2]q

  repository {
    repo_type   = "TfsVersionControl"
    repo_id     = %[3]q
    branch_name = %[3]q
    yml_path    = "azure-pipelines.yml"
  }

  gated_check_in_trigger {
    run_continuous_integration = true
    use_workspace_mappings     = true
    path_filter {
      include = ["$/src"]
    }
  }
}

data "betterado_build_definition" "ds_gated" {
  project_id = %[1]q
  name       = betterado_build_definition.ds_gated.name
}
`, projectID, name, repoID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(projectID),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "gated_check_in_trigger.#", "1"),
					resource.TestCheckResourceAttr(ds, "gated_check_in_trigger.0.run_continuous_integration", "true"),
					resource.TestCheckResourceAttr(ds, "gated_check_in_trigger.0.use_workspace_mappings", "true"),
					resource.TestCheckResourceAttr(ds, "gated_check_in_trigger.0.path_filter.0.include.0", "$/src"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
