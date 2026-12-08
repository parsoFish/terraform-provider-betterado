//go:build all || resource_build_definition_framework

package acceptancetests

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	// cmdLineTaskID is the Azure Pipelines "Command line" task, available in every organisation.
	cmdLineTaskID = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
	// classicProbeTimeout bounds the read-only probe of the project's pipeline settings.
	classicProbeTimeout = 30 * time.Second
)

// skipUnlessClassicPipelinesAllowed skips the test when the shared fixture project cannot hold a
// classic (designer) build pipeline. Azure DevOps refuses to create one ("The classic pipelines
// are disabled for this project / organization") when the organisation-level setting "Disable
// creation of classic build pipelines" is on, and that setting cannot be changed through the
// public API. The probe is a read-only GET of the project's pipeline general settings.
func skipUnlessClassicPipelinesAllowed(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live test")
	}
	testutils.PreCheck(t, nil)
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	project := resolveOrCreateFixtureProject(t, clients)

	url := fmt.Sprintf("%s/%s/_apis/build/generalsettings?api-version=7.1-preview.1",
		strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), project.Id.String())
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatalf("building the settings request: %v", err)
	}
	req.SetBasicAuth("", os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	httpClient := &http.Client{Timeout: classicProbeTimeout}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("reading the project's pipeline settings: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading the project's pipeline settings: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reading the project's pipeline settings: HTTP %d", resp.StatusCode)
	}
	var settings struct {
		DisableClassicBuildPipelineCreation bool `json:"disableClassicBuildPipelineCreation"`
	}
	if err := json.Unmarshal(body, &settings); err != nil {
		t.Fatalf("decoding the project's pipeline settings: %v", err)
	}
	if settings.DisableClassicBuildPipelineCreation {
		t.Skip("classic build pipeline creation is disabled for the fixture project (organisation setting " +
			"\"Disable creation of classic build pipelines\"); an organisation that allows it is required")
	}
}

// TestAccBuildDefinition_Framework_classicJobs creates a classic designer pipeline with an agent
// job (steps, variables, demands, timeouts) and a dependent agentless job, asserts every jobs
// attribute by read-back, then changes them in place and imports the result. It skips when the
// organisation does not allow classic build pipelines.
func TestAccBuildDefinition_Framework_classicJobs(t *testing.T) {
	skipUnlessClassicPipelinesAllowed(t)
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	tfNode := "betterado_build_definition.classic"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: hclBuildDefinitionClassicJobs(name, fixture, false),
				Check: resource.ComposeTestCheckFunc(
					// build-057: jobs make the definition a designer process.
					resource.TestCheckResourceAttr(tfNode, "process_type", "1"),
					resource.TestCheckResourceAttr(tfNode, "jobs.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.name", "Build"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.ref_name", "Job_1"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.condition", "succeeded()"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.job_timeout_in_minutes", "30"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.job_cancel_timeout_in_minutes", "5"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.job_authorization_scope", "project"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.variables.Flavour.value", "release"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.target.0.type", "AgentJob"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.target.0.agent_specification", "ubuntu-latest"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.target.0.allow_scripts_auth_access_option", "true"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.target.0.demands.0", "npm"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.0.display_name", "Say hello"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.0.task_id", cmdLineTaskID),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.0.task_version_spec", "2.*"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.0.task_definition_type", "task"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.0.ref_name", "hello"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.0.condition", "succeeded()"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.0.enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.0.always_run", "true"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.0.continue_on_error", "true"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.0.timeout_in_minutes", "5"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.0.retry_count_on_task_failure", "1"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.0.environment.GREETING", "hi"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.0.inputs.script", "echo hello"),
					resource.TestCheckResourceAttr(tfNode, "jobs.1.name", "Gate"),
					resource.TestCheckResourceAttr(tfNode, "jobs.1.dependencies.0.scope", "Job_1"),
					resource.TestCheckResourceAttr(tfNode, "jobs.1.dependencies.0.event", "Completed"),
					resource.TestCheckResourceAttr(tfNode, "jobs.1.target.0.type", "AgentlessJob"),
					checkBuildDefinitionAPI(tfNode, func(def *build.BuildDefinition) error {
						process, ok := def.Process.(map[string]interface{})
						if !ok || process["type"] != float64(1) {
							return fmt.Errorf("service process = %v, want a designer process (type 1)", def.Process)
						}
						if phases, _ := process["phases"].([]interface{}); len(phases) != 2 {
							return fmt.Errorf("service reports %d phases, want 2", len(phases))
						}
						return nil
					}),
					captureBuildDefinitionEvidence(tfNode),
				),
			},
			{
				Config:             hclBuildDefinitionClassicJobs(name, fixture, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// In-place update of job, target, step and variable settings.
			{
				Config: hclBuildDefinitionClassicJobs(name, fixture, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "jobs.0.job_timeout_in_minutes", "60"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.job_cancel_timeout_in_minutes", "10"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.condition", "succeededOrFailed()"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.variables.Flavour.value", "debug"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.target.0.allow_scripts_auth_access_option", "false"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.target.0.execution_options.0.type", "Multi-Configuration"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.target.0.execution_options.0.multipliers", "Flavour"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.target.0.execution_options.0.max_concurrency", "2"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.0.display_name", "Say goodbye"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.0.enabled", "false"),
					resource.TestCheckResourceAttr(tfNode, "jobs.0.steps.0.inputs.script", "echo goodbye"),
					// The Gate job of the updated configuration: a job variable, and a server job that is
					// Multi-Configuration over it. The addresses are held by
					// TestFlattenJobs_UpdatedClassicJobsAddressesTheAcceptanceTestAsserts.
					resource.TestCheckResourceAttr(tfNode, "jobs.1.variables.Matrix.value", "a"),
					resource.TestCheckResourceAttr(tfNode, "jobs.1.target.0.server_execution_options_type", "Multi-Configuration"),
					resource.TestCheckResourceAttr(tfNode, "jobs.1.target.0.execution_options.0.type", "Multi-Configuration"),
					resource.TestCheckResourceAttr(tfNode, "jobs.1.target.0.execution_options.0.multipliers", "Matrix"),
				),
			},
			{
				Config:             hclBuildDefinitionClassicJobs(name, fixture, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				// The queue override is shown only when configured.
				// The service may not echo the agent pool image of a job on import, as it does not for the definition's own.
				ImportStateVerifyIgnore: append([]string{"jobs.0.target.0.agent_specification"}, buildDefinitionImportIgnore...),
			},
		},
	})
}

func hclBuildDefinitionClassicJobs(name string, f buildDefinitionFixture, updated bool) string {
	jobTimeout, cancelTimeout, condition, flavour, allowScripts := 30, 5, "succeeded()", "release", "true"
	stepName, stepEnabled, script := "Say hello", "true", "echo hello"
	extra, gateVariables, gateTarget := "\n", "\n", "\n"
	if updated {
		jobTimeout, cancelTimeout, condition, flavour, allowScripts = 60, 10, "succeededOrFailed()", "debug", "false"
		stepName, stepEnabled, script = "Say goodbye", "false", "echo goodbye"
		extra = `
      execution_options {
        type            = "Multi-Configuration"
        multipliers     = "Flavour"
        max_concurrency = 2
      }`
		gateVariables = `
    variables = {
      Matrix = { value = "a" }
    }
`
		gateTarget = `
      server_execution_options_type = "Multi-Configuration"

      execution_options {
        type        = "Multi-Configuration"
        multipliers = "Matrix"
      }`
	}
	return fmt.Sprintf(`
resource "betterado_build_definition" "classic" {
  project_id          = %[1]q
  name                = %[2]q
  agent_specification = "ubuntu-latest"

  repository {
    repo_type   = "TfsGit"
    repo_id     = %[3]q
    branch_name = "refs/heads/main"
  }

  jobs {
    name                          = "Build"
    ref_name                      = "Job_1"
    condition                     = %[6]q
    job_timeout_in_minutes        = %[4]d
    job_cancel_timeout_in_minutes = %[5]d
    job_authorization_scope       = "project"

    variables = {
      Flavour = { value = "%[7]s" }
    }

    target {
      type                             = "AgentJob"
      agent_specification              = "ubuntu-latest"
      allow_scripts_auth_access_option = %[8]s
      demands                          = ["npm"]
%[13]s
    }

    steps {
      display_name                = %[9]q
      task_id                     = %[11]q
      task_version_spec           = "2.*"
      ref_name                    = "hello"
      enabled                     = %[10]s
      always_run                  = true
      continue_on_error           = true
      timeout_in_minutes          = 5
      retry_count_on_task_failure = 1
      environment                 = { GREETING = "hi" }
      inputs                      = { script = "%[12]s" }
    }
  }

  jobs {
    name     = "Gate"
    ref_name = "Job_2"

    dependencies {
      scope = "Job_1"
    }
%[14]s
    target {
      type = "AgentlessJob"
%[15]s
    }
  }
}
`, f.ProjectID, name, f.RepoID, jobTimeout, cancelTimeout, condition, flavour, allowScripts, stepName, stepEnabled, cmdLineTaskID, script, extra, gateVariables, gateTarget)
}

// TestAccBuildDefinition_Framework_classicJobsValidation checks, at plan time, the rules the
// provider enforces before any request reaches the service. It creates nothing.
func TestAccBuildDefinition_Framework_classicJobsValidation(t *testing.T) {
	const agentJob = `
  jobs {
    name     = "A"
    ref_name = "A"
    target {
      type = "AgentJob"
    }
  }`
	cases := map[string]struct {
		jobs, repoExtra, wantErr string
	}{
		"yml_path with jobs": {
			jobs:      agentJob,
			repoExtra: `yml_path = "azure-pipelines.yml"`,
			wantErr:   "leave repository.yml_path empty",
		},
		"duplicate ref_name": {
			jobs: agentJob + `
  jobs {
    name     = "B"
    ref_name = "A"
    target {
      type = "AgentJob"
    }
  }`,
			wantErr: "already used",
		},
		"agent settings on an agentless job": {
			jobs: `
  jobs {
    name     = "A"
    ref_name = "A"
    target {
      type    = "AgentlessJob"
      demands = ["npm"]
    }
  }`,
			wantErr: "applies to an AgentJob only",
		},
		"multi-configuration without multipliers": {
			jobs: `
  jobs {
    name     = "A"
    ref_name = "A"
    target {
      type = "AgentJob"
      execution_options {
        type            = "Multi-Configuration"
        max_concurrency = 2
      }
    }
  }`,
			wantErr: "multipliers must be set",
		},
		"task id is not a GUID": {
			jobs: `
  jobs {
    name     = "A"
    ref_name = "A"
    target {
      type = "AgentJob"
    }
    steps {
      display_name      = "s"
      task_id           = "nope"
      task_version_spec = "1.*"
    }
  }`,
			wantErr: `"nope" given for "jobs[0].steps[0].task_id" is not a UUID`,
		},
	}
	for label, c := range cases {
		t.Run(label, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testutils.PreCheck(t, nil) },
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Steps: []resource.TestStep{{
					Config: fmt.Sprintf(`
resource "betterado_build_definition" "invalid" {
  project_id = "00000000-0000-0000-0000-000000000000"
  name       = "validation-only"
  repository {
    repo_type = "TfsGit"
    repo_id   = "00000000-0000-0000-0000-000000000001"
    %s
  }
  %s
}
`, c.repoExtra, c.jobs),
					PlanOnly: true,
					// Terraform wraps error text at 78 columns, so any run of spaces may be a line break.
					ExpectError: regexp.MustCompile(strings.ReplaceAll(regexp.QuoteMeta(c.wantErr), " ", `\s+`)),
				}},
			})
		})
	}
}
