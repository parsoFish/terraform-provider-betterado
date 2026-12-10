//go:build all || resource_build_definition_framework

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	// The two build options every Azure DevOps organisation offers.
	linkWorkBuildOptionID   = "5d58cc01-7c75-450c-be18-a388ddb129ec"
	createBugBuildOptionID  = "a9db38f9-9fdc-478c-b0f9-464221e58316"
	buildCompletionDeadline = 90 * time.Second
)

// TestAccBuildDefinition_Framework_checkoutOptionsAndComputed sets the repository checkout options to
// non-default values, asserts them and the read-only attributes the service reports, changes them
// in place and imports the result.
func TestAccBuildDefinition_Framework_checkoutOptionsAndComputed(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	tfNode := "betterado_build_definition.checkout"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: hclBuildDefinitionCheckout(name, fixture, false),
				Check: resource.ComposeTestCheckFunc(
					// build-042..045: the checkout options round-trip.
					resource.TestCheckResourceAttr(tfNode, "repository.0.checkout_submodules", "true"),
					resource.TestCheckResourceAttr(tfNode, "repository.0.clean", "true"),
					resource.TestCheckResourceAttr(tfNode, "repository.0.root_folder", "$/acc"),
					resource.TestCheckResourceAttr(tfNode, "repository.0.properties.fetchDepth", "3"),
					resource.TestCheckResourceAttr(tfNode, "repository.0.properties.gitLfsSupport", "true"),
					// build-050, -053, -092, -087..-090: what the service resolved.
					resource.TestCheckResourceAttr(tfNode, "quality", "definition"),
					resource.TestCheckResourceAttrSet(tfNode, "queue_id"),
					resource.TestCheckResourceAttr(tfNode, "process_type", "2"),
					resource.TestCheckResourceAttr(tfNode, "process_resources.endpoints.#", "0"),
					resource.TestCheckResourceAttr(tfNode, "process_resources.files.#", "0"),
					resource.TestCheckResourceAttr(tfNode, "process_resources.queues.#", "0"),
					resource.TestCheckResourceAttr(tfNode, "process_resources.variable_groups.#", "0"),
					// build-099: a definition that was never run has no completed build.
					resource.TestCheckNoResourceAttr(tfNode, "latest_completed_build.id"),
					checkBuildDefinitionAPI(tfNode, func(def *build.BuildDefinition) error {
						repo := def.Repository
						if repo == nil || repo.CheckoutSubmodules == nil || !*repo.CheckoutSubmodules {
							return fmt.Errorf("service checkoutSubmodules = %v, want true", repo)
						}
						if repo.Clean == nil || *repo.Clean != "true" {
							return fmt.Errorf("service clean = %v, want true", repo.Clean)
						}
						if def.Queue == nil || def.Queue.Id == nil {
							return fmt.Errorf("service reported no queue id")
						}
						return nil
					}),
					captureBuildDefinitionEvidence(tfNode),
				),
			},
			{Config: hclBuildDefinitionCheckout(name, fixture, false), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hclBuildDefinitionCheckout(name, fixture, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "repository.0.checkout_submodules", "false"),
					resource.TestCheckResourceAttr(tfNode, "repository.0.clean", "false"),
					resource.TestCheckResourceAttr(tfNode, "repository.0.root_folder", "$/acc2"),
					resource.TestCheckResourceAttr(tfNode, "repository.0.properties.fetchDepth", "5"),
					resource.TestCheckNoResourceAttr(tfNode, "repository.0.properties.gitLfsSupport"),
				),
			},
			{Config: hclBuildDefinitionCheckout(name, fixture, true), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportStateVerifyIgnore: buildDefinitionImportIgnore,
			},
		},
	})
}

func hclBuildDefinitionCheckout(name string, f buildDefinitionFixture, updated bool) string {
	submodules, clean, root, props := true, "true", "$/acc", `{ fetchDepth = "3", gitLfsSupport = "true" }`
	if updated {
		submodules, clean, root, props = false, "false", "$/acc2", `{ fetchDepth = "5" }`
	}
	return fmt.Sprintf(`
resource "betterado_build_definition" "checkout" {
  project_id = %[1]q
  name       = %[2]q

  repository {
    repo_type           = "TfsGit"
    repo_id             = %[3]q
    branch_name         = "refs/heads/main"
    yml_path            = "azure-pipelines.yml"
    checkout_submodules = %[4]t
    clean               = %[5]q
    root_folder         = %[6]q
    properties          = %[7]s
  }
}
`, f.ProjectID, name, f.RepoID, submodules, clean, root, props)
}

// TestAccBuildDefinition_Framework_optionsPropertiesAndParameters covers the classic build options,
// the property bag and the process parameter schema, each with non-default values, an in-place
// update, removal, and an import.
func TestAccBuildDefinition_Framework_optionsPropertiesAndParameters(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	tfNode := "betterado_build_definition.extras"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: hclBuildDefinitionExtras(name, fixture, 0),
				Check: resource.ComposeTestCheckFunc(
					// build-018..020: options.
					resource.TestCheckResourceAttr(tfNode, "option.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "option.0.definition_id", linkWorkBuildOptionID),
					resource.TestCheckResourceAttr(tfNode, "option.0.enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "option.0.inputs.branchFilters", `["+refs/heads/main"]`),
					resource.TestCheckResourceAttr(tfNode, "option.1.definition_id", createBugBuildOptionID),
					resource.TestCheckResourceAttr(tfNode, "option.1.enabled", "false"),
					// build-010: properties.
					resource.TestCheckResourceAttr(tfNode, "properties.owner", "platform"),
					// build-021..023: process parameters.
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.inputs.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.inputs.0.name", "env"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.inputs.0.label", "Environment"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.inputs.0.type", "pickList"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.inputs.0.default_value", "dev"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.inputs.0.required", "true"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.inputs.0.group_name", "deploy"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.inputs.0.help_markdown", "pick one"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.inputs.0.options.prod", "Production"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.inputs.0.aliases.0", "environment"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.inputs.0.validation.0.message", "dev or prod"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.inputs.1.name", "flag"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.source_definitions.0.selector", "$.items"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.data_source_bindings.0.data_source_name", "Projects"),
					checkBuildDefinitionAPI(tfNode, func(def *build.BuildDefinition) error {
						if def.Options == nil || len(*def.Options) != 2 {
							return fmt.Errorf("service options = %v, want 2", def.Options)
						}
						if def.ProcessParameters == nil || def.ProcessParameters.Inputs == nil || len(*def.ProcessParameters.Inputs) != 2 {
							return fmt.Errorf("service processParameters = %v, want 2 inputs", def.ProcessParameters)
						}
						return nil
					}),
				),
			},
			{Config: hclBuildDefinitionExtras(name, fixture, 0), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hclBuildDefinitionExtras(name, fixture, 1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "option.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "option.0.enabled", "false"),
					resource.TestCheckResourceAttr(tfNode, "option.0.inputs.branchFilters", `["+refs/heads/release"]`),
					resource.TestCheckResourceAttr(tfNode, "option.1.enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "properties.owner", "security"),
					resource.TestCheckResourceAttr(tfNode, "properties.tier", "1"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.inputs.0.default_value", "prod"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.inputs.0.options.test", "Test"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.0.inputs.#", "2"),
				),
			},
			{Config: hclBuildDefinitionExtras(name, fixture, 1), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportStateVerifyIgnore: buildDefinitionImportIgnore,
			},
			// Removing the blocks removes the options and the parameter schema, and an empty bag
			// empties the properties.
			{
				Config: hclBuildDefinitionExtras(name, fixture, 2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "option.#", "0"),
					resource.TestCheckResourceAttr(tfNode, "properties.%", "0"),
					resource.TestCheckResourceAttr(tfNode, "process_parameters.#", "0"),
					checkBuildDefinitionAPI(tfNode, func(def *build.BuildDefinition) error {
						if def.Options != nil && len(*def.Options) != 0 {
							return fmt.Errorf("service still has options %v", *def.Options)
						}
						if def.ProcessParameters != nil && def.ProcessParameters.Inputs != nil && len(*def.ProcessParameters.Inputs) != 0 {
							return fmt.Errorf("service still has process parameters")
						}
						return nil
					}),
				),
			},
			{Config: hclBuildDefinitionExtras(name, fixture, 2), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// hclBuildDefinitionExtras renders phase 0 (create), 1 (update) or 2 (everything removed).
func hclBuildDefinitionExtras(name string, f buildDefinitionFixture, phase int) string {
	if phase == 2 {
		return fmt.Sprintf(`
resource "betterado_build_definition" "extras" {
  project_id = %[1]q
  name       = %[2]q

  repository {
    repo_type   = "TfsGit"
    repo_id     = %[3]q
    branch_name = "refs/heads/main"
    yml_path    = "azure-pipelines.yml"
  }

  properties = {}
}
`, f.ProjectID, name, f.RepoID)
	}
	branch, linkEnabled, bugEnabled, owner, tier, defaultEnv, extraOption := "main", "true", "false", "platform", "", "dev", ""
	if phase == 1 {
		branch, linkEnabled, bugEnabled, owner, tier, defaultEnv = "release", "false", "true", "security", `    tier  = "1"`, "prod"
		extraOption = `
      options = {
        dev  = "Development"
        prod = "Production"
        test = "Test"
      }`
	}
	if extraOption == "" {
		extraOption = `
      options = {
        dev  = "Development"
        prod = "Production"
      }`
	}
	return fmt.Sprintf(`
resource "betterado_build_definition" "extras" {
  project_id = %[10]q
  name       = %[11]q

  repository {
    repo_type   = "TfsGit"
    repo_id     = %[12]q
    branch_name = "refs/heads/main"
    yml_path    = "azure-pipelines.yml"
  }

  properties = {
    owner = %[4]q
%[5]s
  }

  option {
    definition_id = %[6]q
    enabled       = %[1]s
    inputs = {
      branchFilters = jsonencode(["+refs/heads/%[2]s"])
    }
  }

  option {
    definition_id = %[7]q
    enabled       = %[3]s
  }

  process_parameters {
    inputs {
      name          = "env"
      label         = "Environment"
      type          = "pickList"
      default_value = %[8]q
      required      = true
      group_name    = "deploy"
      help_markdown = "pick one"
      aliases       = ["environment"]
%[9]s
      validation {
        expression = "isIn(value, 'dev', 'prod', 'test')"
        message    = "dev or prod"
      }
    }

    inputs {
      name = "flag"
    }

    source_definitions {
      selector = "$.items"
      target   = "env"
    }

    data_source_bindings {
      data_source_name = "Projects"
      target           = "env"
      request_verb     = "GET"
      parameters = {
        top = "10"
      }
    }
  }
}
`, linkEnabled, branch, bugEnabled, owner, tier, linkWorkBuildOptionID, createBugBuildOptionID, defaultEnv, extraOption, f.ProjectID, name, f.RepoID)
}

// TestAccBuildDefinition_Framework_latestCompletedBuild runs the definition once (queued then
// cancelled, which needs no agent) and asserts the latest and latest completed build the service
// reports on the next refresh.
func TestAccBuildDefinition_Framework_latestCompletedBuild(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	tfNode := "betterado_build_definition.runs"
	hcl := fmt.Sprintf(`
resource "betterado_build_definition" "runs" {
  project_id = %[1]q
  name       = %[2]q

  repository {
    repo_type   = "TfsGit"
    repo_id     = %[3]q
    branch_name = "refs/heads/main"
    yml_path    = "azure-pipelines.yml"
  }
}
`, fixture.ProjectID, name, fixture.RepoID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: hcl,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(tfNode, "latest_build.id"),
					resource.TestCheckNoResourceAttr(tfNode, "latest_completed_build.id"),
				),
			},
			{
				// The refresh before this step's plan picks the finished build up.
				PreConfig: func() { runAndCancelBuild(t, fixture, name) },
				Config:    hcl,
				Check: resource.ComposeTestCheckFunc(
					// build-098 and build-099: both are the one build, completed by the cancellation.
					resource.TestCheckResourceAttrSet(tfNode, "latest_build.id"),
					resource.TestCheckResourceAttrSet(tfNode, "latest_completed_build.id"),
					resource.TestCheckResourceAttrPair(tfNode, "latest_completed_build.id", tfNode, "latest_build.id"),
					resource.TestCheckResourceAttr(tfNode, "latest_completed_build.status", "completed"),
					resource.TestCheckResourceAttr(tfNode, "latest_completed_build.result", "canceled"),
					resource.TestCheckResourceAttrSet(tfNode, "latest_completed_build.build_number"),
					resource.TestCheckResourceAttrSet(tfNode, "latest_completed_build.queue_time"),
				),
			},
			{Config: hcl, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// runAndCancelBuild commits a pipeline file to the fixture repository, queues the named
// definition and cancels the build, which completes it without an agent, then waits until the
// service reports the definition's latest completed build.
func runAndCancelBuild(t *testing.T, f buildDefinitionFixture, definitionName string) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("runAndCancelBuild: client: %v", err)
	}
	branch, oldID, yaml := "refs/heads/main", "0000000000000000000000000000000000000000", "trigger: none\npool:\n  vmImage: ubuntu-latest\nsteps:\n- script: echo hello\n"
	filePath, comment := "/azure-pipelines.yml", "pipeline"
	if _, err := clients.GitReposClient.CreatePush(context.Background(), git.CreatePushArgs{
		RepositoryId: &f.RepoID, Project: &f.ProjectID,
		Push: &git.GitPush{
			RefUpdates: &[]git.GitRefUpdate{{Name: &branch, OldObjectId: &oldID}},
			Commits: &[]git.GitCommitRef{{Comment: &comment, Changes: &[]interface{}{git.Change{
				ChangeType: &git.VersionControlChangeTypeValues.Add,
				Item:       git.GitItem{Path: &filePath},
				NewContent: &git.ItemContent{ContentType: &git.ItemContentTypeValues.RawText, Content: &yaml},
			}}}},
		},
	}); err != nil {
		t.Fatalf("runAndCancelBuild: pushing the pipeline file: %v", err)
	}
	defs, err := clients.BuildClient.GetDefinitions(context.Background(), build.GetDefinitionsArgs{Project: &f.ProjectID, Name: &definitionName})
	if err != nil || defs == nil || len(defs.Value) != 1 || defs.Value[0].Id == nil {
		t.Fatalf("runAndCancelBuild: looking up definition %q: %v (%v)", definitionName, err, defs)
	}
	defID := *defs.Value[0].Id
	queued, err := clients.BuildClient.QueueBuild(context.Background(), build.QueueBuildArgs{
		Build:   &build.Build{Definition: &build.DefinitionReference{Id: &defID}},
		Project: &f.ProjectID,
	})
	if err != nil || queued == nil || queued.Id == nil {
		t.Fatalf("runAndCancelBuild: queueing a build: %v", err)
	}
	cancelling := build.BuildStatusValues.Cancelling
	if _, err := clients.BuildClient.UpdateBuild(context.Background(), build.UpdateBuildArgs{
		Build: &build.Build{Status: &cancelling}, Project: &f.ProjectID, BuildId: queued.Id,
	}); err != nil {
		t.Fatalf("runAndCancelBuild: cancelling build %d: %v", *queued.Id, err)
	}
	include := true
	deadline := time.Now().Add(buildCompletionDeadline)
	for {
		def, err := clients.BuildClient.GetDefinition(context.Background(), build.GetDefinitionArgs{Project: &f.ProjectID, DefinitionId: &defID, IncludeLatestBuilds: &include})
		if err != nil {
			t.Fatalf("runAndCancelBuild: reading the definition: %v", err)
		}
		if def.LatestCompletedBuild != nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("runAndCancelBuild: build %d was not reported completed within %s", *queued.Id, buildCompletionDeadline)
		}
		time.Sleep(2 * time.Second)
	}
}

// TestAccBuildDefinition_Framework_retentionRuleNeedsClassic checks at plan time that a YAML
// pipeline cannot carry retention rules: the service drops them silently, so the provider rejects
// the configuration instead.
func TestAccBuildDefinition_Framework_retentionRuleNeedsClassic(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_build_definition" "retention" {
  project_id = %[1]q
  name       = %[2]q

  repository {
    repo_type   = "TfsGit"
    repo_id     = %[3]q
    branch_name = "refs/heads/main"
    yml_path    = "azure-pipelines.yml"
  }

  retention_rule {
    days_to_keep = 7
  }
}
`, fixture.ProjectID, name, fixture.RepoID),
				ExpectError: regexp.MustCompile(`(?s)retention_rule needs a classic\s+pipeline`),
			},
			{
				Config: fmt.Sprintf(`
resource "betterado_build_definition" "retention" {
  project_id   = %[1]q
  name         = %[2]q
  process_type = 1

  repository {
    repo_type   = "TfsGit"
    repo_id     = %[3]q
    branch_name = "refs/heads/main"
  }
}
`, fixture.ProjectID, name, fixture.RepoID),
				ExpectError: regexp.MustCompile(`(?s)process_type 1 is a classic designer pipeline`),
			},
		},
	})
}

// TestAccBuildDefinition_Framework_retentionRule defines retention rules on a classic designer
// pipeline. It skips when the organisation does not allow classic build pipelines.
func TestAccBuildDefinition_Framework_retentionRule(t *testing.T) {
	skipUnlessClassicPipelinesAllowed(t)
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	tfNode := "betterado_build_definition.retention"

	hcl := func(days int, branch string, deleteRecord bool) string {
		return fmt.Sprintf(`
resource "betterado_build_definition" "retention" {
  project_id   = %[1]q
  name         = %[2]q
  process_type = 1

  repository {
    repo_type   = "TfsGit"
    repo_id     = %[3]q
    branch_name = "refs/heads/main"
  }

  jobs {
    name     = "Build"
    ref_name = "Job_1"

    target {
      type = "AgentJob"
    }

    steps {
      display_name      = "Say hello"
      task_id           = %[7]q
      task_version_spec = "2.*"
      inputs            = { script = "echo hello" }
    }
  }

  retention_rule {
    branches                 = ["+refs/heads/%[5]s"]
    artifacts                = ["drop"]
    artifact_types_to_delete = ["FilePath"]
    days_to_keep             = %[4]d
    minimum_to_keep          = 2
    delete_build_record      = %[6]t
    delete_test_results      = false
  }
}
`, fixture.ProjectID, name, fixture.RepoID, days, branch, deleteRecord, cmdLineTaskID)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: hcl(7, "main", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "process_type", "1"),
					resource.TestCheckResourceAttr(tfNode, "retention_rule.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "retention_rule.0.branches.0", "+refs/heads/main"),
					resource.TestCheckResourceAttr(tfNode, "retention_rule.0.artifacts.0", "drop"),
					resource.TestCheckResourceAttr(tfNode, "retention_rule.0.artifact_types_to_delete.0", "FilePath"),
					resource.TestCheckResourceAttr(tfNode, "retention_rule.0.days_to_keep", "7"),
					resource.TestCheckResourceAttr(tfNode, "retention_rule.0.minimum_to_keep", "2"),
					resource.TestCheckResourceAttr(tfNode, "retention_rule.0.delete_build_record", "false"),
					resource.TestCheckResourceAttr(tfNode, "retention_rule.0.delete_test_results", "false"),
				),
			},
			{Config: hcl(7, "main", false), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hcl(14, "release", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "retention_rule.0.branches.0", "+refs/heads/release"),
					resource.TestCheckResourceAttr(tfNode, "retention_rule.0.days_to_keep", "14"),
					resource.TestCheckResourceAttr(tfNode, "retention_rule.0.delete_build_record", "true"),
				),
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportStateVerifyIgnore: append([]string{"jobs.0.target.0.agent_specification"}, buildDefinitionImportIgnore...),
			},
		},
	})
}
