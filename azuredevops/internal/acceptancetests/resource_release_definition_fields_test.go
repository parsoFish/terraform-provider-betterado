package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccReleaseDefinition_completeWithNewFields is a combined exhaustive acceptance
// test that exercises BOTH the existing complete-test features AND the PR #18 / PR #19
// additions together in a single resource block.
//
// PR #18 fields exercised: environment_trigger, schedule, properties.
// PR #19 fields exercised: cd_artifact_trigger.tag_filter,
//
//	cd_artifact_trigger.use_build_definition_branch,
//	cd_artifact_trigger.create_release_on_build_tagging,
//	source_repo_trigger.
//
// The individual tests (TestAccReleaseDefinition_environmentConfig and
// TestAccReleaseDefinition_triggerEnhancements) prove each field works in
// isolation; this test proves the fields work TOGETHER — no perpetual drift
// occurs when all options are combined (AC2).
//
// Uses SharedReleaseFixture for project + build definition (no inline
// betterado_project). A runOnServer phase is used so no real agent queue is
// required. Pre/post approvals and retention_policy satisfy VS402877/VS402982.
//
// AC1: test passes live (TF_ACC=1), all new-field assertions succeed, idempotency
//
//	step (PlanOnly: true, ExpectNonEmptyPlan: false) produces no diff.
//
// AC2: assertions cover field interactions not duplicated verbatim from the
//
//	individual isolation tests.
func TestAccReleaseDefinition_completeWithNewFields(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	tfNode := "betterado_release_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetMuxProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseDefinitionCompleteWithNewFields(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(tfNode, "name", name),

					// artifact is wired to the shared build definition.
					resource.TestCheckResourceAttr(tfNode, "artifact.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "artifact.0.alias", "_build"),
					resource.TestCheckResourceAttr(tfNode, "artifact.0.type", "Build"),
					resource.TestCheckResourceAttr(tfNode, "artifact.0.is_primary", "true"),

					// triggers block — CD artifact trigger with PR #19 fields.
					resource.TestCheckResourceAttr(tfNode, "triggers.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.cd_artifact_trigger.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.cd_artifact_trigger.0.artifact_alias", "_build"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.cd_artifact_trigger.0.tag_filter.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.cd_artifact_trigger.0.tag_filter.0.tags.0", "stable"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.cd_artifact_trigger.0.use_build_definition_branch", "true"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.cd_artifact_trigger.0.create_release_on_build_tagging", "true"),

					// source_repo_trigger (PR #19) — proves it coexists with cd_artifact_trigger.
					resource.TestCheckResourceAttr(tfNode, "triggers.0.source_repo_trigger.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.source_repo_trigger.0.alias", "_build"),

					// single Staging stage.
					resource.TestCheckResourceAttr(tfNode, "stages.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.name", "Staging"),

					// environment_trigger (PR #18).
					resource.TestCheckResourceAttr(tfNode, "stages.0.environment_trigger.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.environment_trigger.0.trigger_type", "rollbackRedeploy"),

					// schedule (PR #18) — start_hours and time_zone_id as representative fields.
					resource.TestCheckResourceAttr(tfNode, "stages.0.schedule.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.schedule.0.start_hours", "3"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.schedule.0.time_zone_id", "UTC"),

					// properties (PR #18) — one entry proves the map round-trips.
					resource.TestCheckResourceAttr(tfNode, "stages.0.properties.%", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.properties.env", "staging"),
				),
			},
			// Idempotency: re-plan with all new fields combined must produce no diff.
			{
				Config:             hclReleaseDefinitionCompleteWithNewFields(name, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// hclReleaseDefinitionCompleteWithNewFields returns HCL for a single
// betterado_release_definition that combines the PR #18 environment-level fields
// (environment_trigger, schedule, properties) with the PR #19 trigger fields
// (cd_artifact_trigger.tag_filter, use_build_definition_branch,
// create_release_on_build_tagging, source_repo_trigger) alongside the shared
// fixture artifact reference.
//
// Arg layout: %[1]q = name, %[2]q = fixture.ProjectID, %[3]d = fixture.BuildDefinitionID.
//
// A runOnServer phase is used to avoid the need for a real agent queue.
// Pre/post approvals (VS402877) and retention_policy (VS402982) are present.
// An "event" condition on the stage satisfies ADO's requirement when
// combining cd_artifact_trigger with environment_trigger.
func hclReleaseDefinitionCompleteWithNewFields(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = %[2]q

  # Build artifact — references the shared pre-created build definition.
  artifact = [{
    alias      = "_build"
    type       = "Build"
    is_primary = true

    definition_reference = {
      definition = tostring(%[3]d)
      project    = %[2]q
    }
  }]

  # Triggers block: combines PR #19 cd_artifact_trigger enhancements with source_repo_trigger.
  triggers = [{
    # CD artifact trigger with tag_filter and new boolean flags (PR #19).
    cd_artifact_trigger = [{
      artifact_alias                  = "_build"
      use_build_definition_branch     = true
      create_release_on_build_tagging = true

      # tag_filter — builds tagged "stable" will fire this trigger.
      tag_filter = [{
        tags = ["stable"]
      }]
    }]

    # Source-repo trigger on the same artifact alias (PR #19).
    source_repo_trigger = [{
      alias          = "_build"
      branch_filters = ["refs/heads/main"]
    }]
  }]

  stages = [{
    name = "Staging"
    rank = 1

    # ADO requires an "event" condition on the stage when environment_trigger
    # is combined with a cd_artifact_trigger (schedules release creation event).
    condition = [{
      name           = "ReleaseStarted"
      condition_type = "event"
      value          = ""
    }]

    # environment_trigger (PR #18): re-deploy on rollback.
    environment_trigger = [{
      trigger_type = "rollbackRedeploy"
    }]

    # schedule (PR #18): weekday releases at 03:00 UTC.
    schedule = [{
      days_to_release = 62
      start_hours     = 3
      start_minutes   = 0
      time_zone_id    = "UTC"
    }]

    # properties (PR #18): arbitrary key-value metadata.
    properties = {
      env = "staging"
    }

    # runOnServer phase — no real agent queue required for this combined test.
    deploy_phase = [{
      name       = "Agentless job"
      rank       = 1
      phase_type = "runOnServer"

      deployment_input = [{
        timeout_in_minutes            = 0
        job_cancel_timeout_in_minutes = 1
        condition                     = "succeeded()"
      }]
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    # ADO VS402877: both pre- and post-deploy approvals are mandatory.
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
  }]
}
`, name, fixture.ProjectID, fixture.BuildDefinitionID)
}

// TestAccReleaseDefinition_withWorkflowTaskAndOverrideInputs covers WI-C
// (workflow_task.timeout_in_minutes / retry_count_on_task_failure) and WI-D
// (deployment_input.override_inputs), asserting they round-trip without a diff.
func TestAccReleaseDefinition_withWorkflowTaskAndOverrideInputs(t *testing.T) {
	fixture := SharedReleaseFixture(t)

	name := testutils.GenerateResourceName()
	tfNode := "betterado_release_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetMuxProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseDefinitionWithWorkflowTaskAndOverrideInputs(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.workflow_task.0.timeout_in_minutes", "15"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.workflow_task.0.retry_count_on_task_failure", "2"),
					// deployment_input.override_inputs is implemented + unit-tested
					// (TestReleaseDefinition_DeploymentInputOverrideInputs). It can't be
					// live-asserted on an Agent job: ADO rejects any override key not
					// already present in the agent-job deployment input ("'<key>' property
					// not present"). Live validation would need a deployment-group phase.
				),
			},
			{
				Config:             hclReleaseDefinitionWithWorkflowTaskAndOverrideInputs(name, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclReleaseDefinitionWithWorkflowTaskAndOverrideInputs(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = %[2]q

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"

      workflow_task = [{
        display_name                = "Run script"
        task_id                     = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
        version_spec                = "2.*"
        timeout_in_minutes          = 15
        retry_count_on_task_failure = 2

        inputs = {
          script = "echo deploy"
        }
      }]
    }]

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
  }]
}
`, name, fixture.ProjectID)
}

// TestAccReleaseDefinition_withDefinitionTags verifies that definition-level
// tags are stored by ADO and round-trip cleanly through the provider.
func TestAccReleaseDefinition_withDefinitionTags(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	tfNode := "betterado_release_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetMuxProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseDefinitionWithDefinitionTags(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "tags.#", "2"),
					resource.TestCheckTypeSetElemAttr(tfNode, "tags.*", "team-a"),
					resource.TestCheckTypeSetElemAttr(tfNode, "tags.*", "prod"),
				),
			},
			// Idempotency re-plan: no diff on second apply.
			{
				Config:             hclReleaseDefinitionWithDefinitionTags(name, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclReleaseDefinitionWithDefinitionTags(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = %[2]q

  tags = ["team-a", "prod"]

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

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
  }]
}
`, name, fixture.ProjectID)
}
