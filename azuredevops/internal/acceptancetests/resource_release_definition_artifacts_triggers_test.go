//go:build (all || resource_release_definition) && !exclude_resource_release_definition

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const releaseDefinitionExtNode = "betterado_release_definition.test"

// releaseDefinitionExtCheckDestroyed asserts every release definition of the test is gone. The
// service can still answer the GET for a few seconds after the delete, and answers an empty body
// rather than an error in places, so the object is inspected and the lookup retried.
func releaseDefinitionExtCheckDestroyed(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_release_definition" {
			continue
		}
		err := testutils.EventuallyGone(func() error {
			def, err := getReleaseDefinitionFromResource(res)
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("looking up release definition %s: %w", res.Primary.ID, err)
			}
			if def == nil || def.Id == nil {
				return nil
			}
			return fmt.Errorf("release definition %s still exists after destroy", res.Primary.ID)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// releaseDefinitionExtLiveDefinition reads the definition of the state back from the service.
func releaseDefinitionExtLiveDefinition(s *terraform.State) (*release.ReleaseDefinition, error) {
	res, ok := s.RootModule().Resources[releaseDefinitionExtNode]
	if !ok {
		return nil, fmt.Errorf("%s not in state", releaseDefinitionExtNode)
	}
	return getReleaseDefinitionFromResource(res)
}

const releaseDefinitionExtApprovals = `
    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
`

// releaseDefinitionExtArtifactHCL is the Build artifact "_build" of the shared fixture, with extra
// attributes spliced in.
func releaseDefinitionExtArtifactHCL(fixture SharedFixtureResult, artifactType, extra string) string {
	return fmt.Sprintf(`
  artifact = [{
    alias      = "_build"
    type       = %[3]q
    is_primary = true

    definition_reference = {
      definition = tostring(%[2]d)
      project    = %[1]q
    }
%[4]s
  }]
`, fixture.ProjectID, fixture.BuildDefinitionID, artifactType, extra)
}

// releaseDefinitionExtServerStage is a stage with an agentless phase, valid without an agent queue.
func releaseDefinitionExtServerStage() string {
	return `
  stages = [{
    name = "Production"
    rank = 1

    condition = [{
      condition_type = "event"
      name           = "ReleaseStarted"
    }]

    deploy_phase = [{
      name       = "Agentless job"
      rank       = 1
      phase_type = "runOnServer"
    }]
` + releaseDefinitionExtApprovals + `
  }]
`
}

// releaseDefinitionExtConfig assembles a release definition from an artifact block, a triggers
// block and a stages block.
func releaseDefinitionExtConfig(name string, fixture SharedFixtureResult, artifact, triggers, stages string) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = %[2]q
%[3]s
%[4]s
%[5]s
}
`, name, fixture.ProjectID, artifact, triggers, stages)
}

// TestAccReleaseDefinition_artifactExtras covers the artifact type validator, the computed
// is_retained and the writable definition_reference_names: set a non-default name, read it back,
// change it, import it.
func TestAccReleaseDefinition_artifactExtras(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()

	names := func(definitionName string) string {
		return fmt.Sprintf(`
    definition_reference_names = {
      definition = %q
      project    = "Contoso Web"
    }`, definitionName)
	}
	config := func(artifactType, definitionName string) string {
		return releaseDefinitionExtConfig(name, fixture,
			releaseDefinitionExtArtifactHCL(fixture, artifactType, names(definitionName)), "", releaseDefinitionExtServerStage())
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionExtCheckDestroyed,
		Steps: []resource.TestStep{
			// An artifact type the service does not serve is rejected at plan time.
			{
				Config:      config("Nuget", "AdventureWorks-ci"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)artifact.*type.*must be one of`),
			},
			{
				Config: config("Build", "AdventureWorks-ci"),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "artifact.0.type", "Build"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "artifact.0.is_retained", "false"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "artifact.0.definition_reference_names.%", "2"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "artifact.0.definition_reference_names.definition", "AdventureWorks-ci"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "artifact.0.definition_reference_names.project", "Contoso Web"),
					func(s *terraform.State) error {
						def, err := releaseDefinitionExtLiveDefinition(s)
						if err != nil {
							return err
						}
						if def.Artifacts == nil || len(*def.Artifacts) != 1 {
							return fmt.Errorf("expected one artifact on the service, got %v", def.Artifacts)
						}
						ref := (*(*def.Artifacts)[0].DefinitionReference)["definition"]
						if ref.Name == nil || *ref.Name != "AdventureWorks-ci" {
							return fmt.Errorf("service holds definition reference name %v, want AdventureWorks-ci", ref.Name)
						}
						return nil
					},
					captureReleaseEvidence(releaseDefinitionExtNode),
				),
			},
			{Config: config("Build", "AdventureWorks-ci"), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      releaseDefinitionExtNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(releaseDefinitionExtNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: config("Build", "AdventureWorks-release"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "artifact.0.definition_reference_names.definition", "AdventureWorks-release"),
				),
			},
			{Config: config("Build", "AdventureWorks-release"), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// releaseDefinitionExtTriggersHCL is the triggers block of TestAccReleaseDefinition_triggerExtras.
func releaseDefinitionExtTriggersHCL(fixture SharedFixtureResult, devTags, statusPolicy string, startMinutes int) string {
	return fmt.Sprintf(`
  triggers = [{
    cd_artifact_trigger = [{
      artifact_alias = "_build"
      trigger_conditions = [
        {
          source_branch = "refs/heads/main"
          tags          = ["main-tag"]
        },
        {
          source_branch                   = "refs/heads/dev"
          tags                            = %[3]s
          create_release_on_build_tagging = true
        },
      ]
    }]

    schedule_trigger = [{
      start_hours     = 3
      start_minutes   = %[5]d
      time_zone_id    = "UTC"
      days_to_release = 62
    }]

    package_trigger = [{
      alias = "_build"
    }]

    pull_request_trigger = [{
      artifact_alias         = "_build"
      target_branches        = ["refs/heads/main"]
      use_artifact_reference = false
      status_policy_name     = %[4]q

      code_repository_reference = {
        system_type = "tfsGit"
        repository_reference = {
          pullRequestProjectId    = %[1]q
          pullRequestRepositoryId = %[2]q
        }
      }
    }]
  }]
`, fixture.ProjectID, fixture.RepoID, devTags, statusPolicy, startMinutes)
}

// TestAccReleaseDefinition_triggerExtras covers per-branch cd trigger conditions, the schedule
// job id, the package trigger and the pull request trigger's status policy and explicit repository.
func TestAccReleaseDefinition_triggerExtras(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	config := func(devTags, statusPolicy string, startMinutes int) string {
		return releaseDefinitionExtConfig(name, fixture,
			releaseDefinitionExtArtifactHCL(fixture, "Build", ""),
			releaseDefinitionExtTriggersHCL(fixture, devTags, statusPolicy, startMinutes),
			releaseDefinitionExtServerStage())
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionExtCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config(`["dev-a", "dev-b"]`, "release-pr-status", 15),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					// Per-branch conditions that differ.
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.cd_artifact_trigger.0.trigger_conditions.#", "2"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.cd_artifact_trigger.0.trigger_conditions.0.source_branch", "refs/heads/main"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.cd_artifact_trigger.0.trigger_conditions.0.tags.0", "main-tag"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.cd_artifact_trigger.0.trigger_conditions.0.create_release_on_build_tagging", "false"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.cd_artifact_trigger.0.trigger_conditions.1.source_branch", "refs/heads/dev"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.cd_artifact_trigger.0.trigger_conditions.1.tags.#", "2"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.cd_artifact_trigger.0.trigger_conditions.1.tags.1", "dev-b"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.cd_artifact_trigger.0.trigger_conditions.1.create_release_on_build_tagging", "true"),
					// Schedule job id.
					resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, "triggers.0.schedule_trigger.0.job_id"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.schedule_trigger.0.start_minutes", "15"),
					// Package trigger.
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.package_trigger.#", "1"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.package_trigger.0.alias", "_build"),
					// Pull request trigger.
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.pull_request_trigger.0.status_policy_name", "release-pr-status"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.pull_request_trigger.0.code_repository_reference.system_type", "tfsGit"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.pull_request_trigger.0.code_repository_reference.repository_reference.pullRequestProjectId", fixture.ProjectID),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.pull_request_trigger.0.code_repository_reference.repository_reference.pullRequestRepositoryId", fixture.RepoID),
					// And the service holds the same per-branch filters.
					func(s *terraform.State) error {
						def, err := releaseDefinitionExtLiveDefinition(s)
						if err != nil {
							return err
						}
						return releaseDefinitionExtCheckLiveConditions(def, map[string][]string{
							"refs/heads/main": {"main-tag"}, "refs/heads/dev": {"dev-a", "dev-b"},
						})
					},
					captureReleaseEvidence(releaseDefinitionExtNode),
				),
			},
			{Config: config(`["dev-a", "dev-b"]`, "release-pr-status", 15), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      releaseDefinitionExtNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(releaseDefinitionExtNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: config(`["dev-a"]`, "release-pr-status-2", 30),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.cd_artifact_trigger.0.trigger_conditions.1.tags.#", "1"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.pull_request_trigger.0.status_policy_name", "release-pr-status-2"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.schedule_trigger.0.start_minutes", "30"),
					resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, "triggers.0.schedule_trigger.0.job_id"),
				),
			},
			{Config: config(`["dev-a"]`, "release-pr-status-2", 30), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// releaseDefinitionExtCheckLiveConditions asserts the artifactSource trigger on the service holds
// exactly the expected tags per source branch.
func releaseDefinitionExtCheckLiveConditions(def *release.ReleaseDefinition, want map[string][]string) error {
	if def.Triggers == nil {
		return fmt.Errorf("service holds no triggers")
	}
	for _, raw := range *def.Triggers {
		trig, ok := raw.(map[string]interface{})
		if !ok || trig["triggerType"] != "artifactSource" {
			continue
		}
		conds, _ := trig["triggerConditions"].([]interface{})
		if len(conds) != len(want) {
			return fmt.Errorf("service holds %d conditions, want %d: %v", len(conds), len(want), conds)
		}
		for _, c := range conds {
			cond, _ := c.(map[string]interface{})
			branch, _ := cond["sourceBranch"].(string)
			var tags []string
			if v, ok := cond["tags"].([]interface{}); ok {
				for _, tag := range v {
					tags = append(tags, fmt.Sprint(tag))
				}
			}
			if strings.Join(tags, ",") != strings.Join(want[branch], ",") {
				return fmt.Errorf("service holds tags %v for %s, want %v", tags, branch, want[branch])
			}
		}
		return nil
	}
	return fmt.Errorf("service holds no artifactSource trigger")
}

// TestAccReleaseDefinition_triggerWideFilters is the regression test of the cd trigger defect:
// tag filter and flags given once for the whole trigger apply to every branch filter, not only to
// the first branch.
func TestAccReleaseDefinition_triggerWideFilters(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	config := func(tags string, onTagging bool) string {
		return releaseDefinitionExtConfig(name, fixture,
			releaseDefinitionExtArtifactHCL(fixture, "Build", ""),
			fmt.Sprintf(`
  triggers = [{
    cd_artifact_trigger = [{
      artifact_alias                  = "_build"
      branch_filters                  = ["refs/heads/main", "refs/heads/release"]
      create_release_on_build_tagging = %[2]t

      tag_filter = [{
        tags = %[1]s
      }]
    }]
  }]
`, tags, onTagging),
			releaseDefinitionExtServerStage())
	}
	check := func(tag string, onTagging string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.cd_artifact_trigger.0.trigger_conditions.#", "2"),
			resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.cd_artifact_trigger.0.trigger_conditions.0.tags.0", tag),
			resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.cd_artifact_trigger.0.trigger_conditions.1.tags.0", tag),
			resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.cd_artifact_trigger.0.trigger_conditions.0.create_release_on_build_tagging", onTagging),
			resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.cd_artifact_trigger.0.trigger_conditions.1.create_release_on_build_tagging", onTagging),
			resource.TestCheckResourceAttr(releaseDefinitionExtNode, "triggers.0.cd_artifact_trigger.0.create_release_on_build_tagging", onTagging),
			func(s *terraform.State) error {
				def, err := releaseDefinitionExtLiveDefinition(s)
				if err != nil {
					return err
				}
				return releaseDefinitionExtCheckLiveConditions(def, map[string][]string{
					"refs/heads/main": {tag}, "refs/heads/release": {tag},
				})
			},
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionExtCheckDestroyed,
		Steps: []resource.TestStep{
			{Config: config(`["nightly"]`, true), Check: check("nightly", "true")},
			{Config: config(`["nightly"]`, true), PlanOnly: true, ExpectNonEmptyPlan: false},
			{Config: config(`["stable"]`, false), Check: check("stable", "false")},
			{Config: config(`["stable"]`, false), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// releaseDefinitionExtPhaseStage is a stage with an agent phase exercising the phase attributes.
func releaseDefinitionExtPhaseStage(refName, mode, items string, continueOnError bool) string {
	return fmt.Sprintf(`
  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"
      ref_name   = %[1]q

      deployment_input = [{
        queue_id  = data.betterado_agent_queue.test.id
        condition = "succeeded()"
        image_id  = 123

        artifacts_download_input = {
          download_inputs = [{
            alias                  = "_build"
            artifact_download_mode = %[2]q
            artifact_items         = %[3]s
            artifact_type          = "Build"
          }]
        }

        parallel_execution = [{
          type                 = "multiConfiguration"
          max_number_of_agents = 2
          multipliers          = ["Configuration"]
          continue_on_error    = %[4]t
        }]
      }]

      workflow_task = [{
        task_id           = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
        display_name      = "Command Line"
        version_spec      = "2.*"
        continue_on_error = %[4]t

        inputs = {
          script = "echo hello"
        }
      }]
    }]
`+releaseDefinitionExtApprovals+`
  }]
`, refName, mode, items, continueOnError)
}

// TestAccReleaseDefinition_phaseExtras covers the deploy phase attributes: reference name, legacy
// image id, per-artifact download control, parallel and task continue-on-error.
func TestAccReleaseDefinition_phaseExtras(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	config := func(refName, mode, items string, continueOnError bool) string {
		return fmt.Sprintf(`
data "betterado_agent_queue" "test" {
  name       = "Azure Pipelines"
  project_id = %[1]q
}
%[2]s`, fixture.ProjectID, releaseDefinitionExtConfig(name, fixture,
			releaseDefinitionExtArtifactHCL(fixture, "Build", ""), "",
			releaseDefinitionExtPhaseStage(refName, mode, items, continueOnError)))
	}
	phase := "stages.0.deploy_phase.0."
	input := phase + "deployment_input.0."

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionExtCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config("myphase", "Selective", `["drop/a.txt"]`, true),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, phase+"ref_name", "myphase"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"image_id", "123"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"artifacts_download_input.download_inputs.#", "1"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"artifacts_download_input.download_inputs.0.alias", "_build"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"artifacts_download_input.download_inputs.0.artifact_download_mode", "Selective"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"artifacts_download_input.download_inputs.0.artifact_items.0", "drop/a.txt"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"artifacts_download_input.download_inputs.0.artifact_type", "Build"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"parallel_execution.0.continue_on_error", "true"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, phase+"workflow_task.0.continue_on_error", "true"),
					// No approvals-and-checks configuration injected a task, so there is no check reference.
					resource.TestCheckNoResourceAttr(releaseDefinitionExtNode, phase+"workflow_task.0.check_config.id"),
					func(s *terraform.State) error {
						def, err := releaseDefinitionExtLiveDefinition(s)
						if err != nil {
							return err
						}
						raw := (*(*def.Environments)[0].DeployPhases)[0].(map[string]interface{})
						di, _ := raw["deploymentInput"].(map[string]interface{})
						if raw["refName"] != "myphase" || di["imageId"] != float64(123) {
							return fmt.Errorf("service holds refName %v imageId %v, want myphase 123", raw["refName"], di["imageId"])
						}
						return nil
					},
					captureReleaseEvidence(releaseDefinitionExtNode),
				),
			},
			{Config: config("myphase", "Selective", `["drop/a.txt"]`, true), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      releaseDefinitionExtNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(releaseDefinitionExtNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: config("otherphase", "Skip", `[]`, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, phase+"ref_name", "otherphase"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"artifacts_download_input.download_inputs.0.artifact_download_mode", "Skip"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"artifacts_download_input.download_inputs.0.artifact_items.#", "0"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"parallel_execution.0.continue_on_error", "false"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, phase+"workflow_task.0.continue_on_error", "false"),
				),
			},
			{Config: config("otherphase", "Skip", `[]`, false), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccReleaseDefinition_machineGroupPhase covers a deployment group phase and its inputs:
// health option, health percent and target tags. It needs a deployment group, which an
// organisation that disables classic pipelines refuses to create.
func TestAccReleaseDefinition_machineGroupPhase(t *testing.T) {
	if os.Getenv("AZDO_TEST_CLASSIC_PIPELINES") == "" {
		t.Skip("AZDO_TEST_CLASSIC_PIPELINES not set: the organisation disables classic pipelines and refuses to create a deployment group")
	}
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	config := func(percent int, tags string) string {
		return fmt.Sprintf(`
resource "betterado_deployment_group" "test" {
  project_id = %[1]q
  name       = %[2]q
}
%[3]s`, fixture.ProjectID, name, releaseDefinitionExtConfig(name, fixture, "", "", fmt.Sprintf(`
  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Deployment group job"
      rank       = 1
      phase_type = "machineGroupBasedDeployment"

      deployment_input = [{
        queue_id                 = betterado_deployment_group.test.id
        condition                = "succeeded()"
        deployment_health_option = "Custom"
        health_percent           = %[1]d
        tags                     = %[2]s
      }]

      workflow_task = [{
        task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
        display_name = "Command Line"
        version_spec = "2.*"

        inputs = {
          script = "echo hello"
        }
      }]
    }]
`+releaseDefinitionExtApprovals+`
  }]
`, percent, tags)))
	}
	input := "stages.0.deploy_phase.0.deployment_input.0."

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionExtCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config(60, `["web", "db"]`),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.deploy_phase.0.phase_type", "machineGroupBasedDeployment"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"deployment_health_option", "Custom"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"health_percent", "60"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"tags.#", "2"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"tags.0", "web"),
					captureReleaseEvidence(releaseDefinitionExtNode),
				),
			},
			{Config: config(60, `["web", "db"]`), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      releaseDefinitionExtNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(releaseDefinitionExtNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: config(80, `["web"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"health_percent", "80"),
					resource.TestCheckResourceAttr(releaseDefinitionExtNode, input+"tags.#", "1"),
				),
			},
			{Config: config(80, `["web"]`), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
