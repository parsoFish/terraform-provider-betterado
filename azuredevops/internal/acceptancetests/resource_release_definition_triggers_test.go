package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccReleaseDefinition_triggerEnhancements verifies the trigger-enhancement fields
// introduced in the INIT-2026-06-08 initiative:
//   - cd_artifact_trigger.tag_filter (build-tag list; ADO 7.1 does not persist the SDK regex tagFilter — verified live)
//   - cd_artifact_trigger.use_build_definition_branch
//   - cd_artifact_trigger.create_release_on_build_tagging
//   - source_repo_trigger (alias + branch_filters)
//
// Uses SharedReleaseFixture for the project + build definition so no inline
// betterado_project is needed.  A runOnServer phase avoids requiring a real
// agent queue.  Pre/post approvals and retention_policy satisfy VS402877/VS402982.
func TestAccReleaseDefinition_triggerEnhancements(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	tfNode := "betterado_release_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetMuxProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseDefinitionTriggerEnhancements(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					// Triggers block: 1 entry containing both trigger types.
					resource.TestCheckResourceAttr(tfNode, "triggers.#", "1"),
					// CD artifact trigger assertions.
					resource.TestCheckResourceAttr(tfNode, "triggers.0.cd_artifact_trigger.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.cd_artifact_trigger.0.artifact_alias", "_build"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.cd_artifact_trigger.0.tag_filter.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.cd_artifact_trigger.0.tag_filter.0.tags.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.cd_artifact_trigger.0.tag_filter.0.tags.0", "stable"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.cd_artifact_trigger.0.use_build_definition_branch", "true"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.cd_artifact_trigger.0.create_release_on_build_tagging", "true"),
					// Source repo trigger assertions.
					resource.TestCheckResourceAttr(tfNode, "triggers.0.source_repo_trigger.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.source_repo_trigger.0.alias", "_build"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.source_repo_trigger.0.branch_filters.#", "1"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclReleaseDefinitionTriggerEnhancements(name, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// hclReleaseDefinitionTriggerEnhancements returns HCL for a betterado_release_definition
// that exercises cd_artifact_trigger (tag_filter, use_build_definition_branch,
// create_release_on_build_tagging) and source_repo_trigger.
// Arg layout: %[1]q = name, %[2]q = fixture.ProjectID, %[3]d = fixture.BuildDefinitionID.
func hclReleaseDefinitionTriggerEnhancements(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = %[2]q

  # Build artifact — links to the fixture's pre-created build definition.
  artifact = [{
    alias      = "_build"
    type       = "Build"
    is_primary = true

    definition_reference = {
      definition = tostring(%[3]d)
      project    = %[2]q
    }
  }]

  # Triggers block exercises cd_artifact_trigger (tag_filter, use_build_definition_branch,
  # create_release_on_build_tagging) and source_repo_trigger — attribute (array) syntax.
  triggers = [{
    cd_artifact_trigger = [{
      artifact_alias                  = "_build"
      use_build_definition_branch     = true
      create_release_on_build_tagging = true

      tag_filter = [{
        tags = ["stable"]
      }]
    }]

    source_repo_trigger = [{
      alias          = "_build"
      branch_filters = ["refs/heads/main"]
    }]
  }]

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agentless job"
      rank       = 1
      phase_type = "runOnServer"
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
`, name, fixture.ProjectID, fixture.BuildDefinitionID)
}

// TestAccReleaseDefinition_withContainerImageTrigger verifies that a
// container_image_trigger round-trips through the ADO Release API.
//
// AC2/WI-5: apply succeeds, triggers.0.container_image_trigger.0.artifact_alias and
// .label round-trip cleanly, idempotency re-plan produces no diff, destroy cleans up.
// AC4/WI-5: captureReleaseEvidence is called while the resource is live (before destroy)
// so .forge/live-evidence/acceptance-resource.json is written with the real vsrm REST GET URL.
func TestAccReleaseDefinition_withContainerImageTrigger(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	tfNode := "betterado_release_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetMuxProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseDefinitionWithContainerImageTrigger(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(tfNode, "triggers.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.container_image_trigger.#", "1"),
					resource.TestCheckResourceAttr(tfNode,
						"triggers.0.container_image_trigger.0.artifact_alias", "_build"),
					resource.TestCheckResourceAttr(tfNode,
						"triggers.0.container_image_trigger.0.label", "latest"),
					captureReleaseEvidence(tfNode),
				),
			},
			{
				Config:             hclReleaseDefinitionWithContainerImageTrigger(name, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// hclReleaseDefinitionWithContainerImageTrigger returns HCL for a
// betterado_release_definition that exercises the container_image_trigger block
// inside the triggers block. The artifact alias "_build" matches the fixture's
// build artifact alias (fixture wires a Build artifact with alias "_build").
//
// A runOnServer phase avoids requiring a real agent queue for this focused test.
// Pre/post approvals (VS402877) and retention_policy (VS402982) are present.
// Arg layout: %[1]q = name, %[2]q = fixture.ProjectID, %[3]d = fixture.BuildDefinitionID.
func hclReleaseDefinitionWithContainerImageTrigger(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = %[2]q

  # Build artifact — required so the container_image_trigger can reference
  # artifact alias "_build". Uses the fixture's pre-created build definition.
  artifact = [{
    alias      = "_build"
    type       = "Build"
    is_primary = true

    definition_reference = {
      definition = tostring(%[3]d)
      project    = %[2]q
    }
  }]

  # Triggers block: one container_image_trigger on the "_build" artifact alias — attribute syntax.
  triggers = [{
    container_image_trigger = [{
      artifact_alias = "_build"
      label          = "latest"
    }]
  }]

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agentless job"
      rank       = 1
      phase_type = "runOnServer"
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
`, name, fixture.ProjectID, fixture.BuildDefinitionID)
}

// ─── pull_request_trigger test ───────────────────────────────────────────────

// TestAccReleaseDefinition_withPullRequestTrigger verifies that a
// pull_request_trigger round-trips through the ADO Release API.
//
// A runOnServer phase avoids requiring a real agent queue for this focused test.
// Pre/post approvals (VS402877) and retention_policy (VS402982) are present.
// Idempotency re-plan step asserts no perpetual diff (ExpectNonEmptyPlan: false).
func TestAccReleaseDefinition_withPullRequestTrigger(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	tfNode := "betterado_release_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetMuxProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseDefinitionWithPullRequestTrigger(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(tfNode, "triggers.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.pull_request_trigger.#", "1"),
					resource.TestCheckResourceAttr(tfNode,
						"triggers.0.pull_request_trigger.0.artifact_alias", "_build"),
					resource.TestCheckResourceAttr(tfNode,
						"triggers.0.pull_request_trigger.0.target_branches.#", "1"),
					resource.TestCheckResourceAttr(tfNode,
						"triggers.0.pull_request_trigger.0.target_branches.0", "refs/heads/main"),
					resource.TestCheckResourceAttr(tfNode,
						"triggers.0.pull_request_trigger.0.tags.#", "1"),
					resource.TestCheckResourceAttr(tfNode,
						"triggers.0.pull_request_trigger.0.tags.0", "ready"),
				),
			},
			{
				Config:             hclReleaseDefinitionWithPullRequestTrigger(name, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// hclReleaseDefinitionWithPullRequestTrigger returns HCL for a
// betterado_release_definition that exercises the pull_request_trigger block.
// Arg layout: %[1]q = name, %[2]q = fixture.ProjectID, %[3]d = fixture.BuildDefinitionID.
func hclReleaseDefinitionWithPullRequestTrigger(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = %[2]q

  # Build artifact — provides the "_build" alias referenced by the pull_request_trigger.
  artifact = [{
    alias      = "_build"
    type       = "Build"
    is_primary = true

    definition_reference = {
      definition = tostring(%[3]d)
      project    = %[2]q
    }
  }]

  # Triggers block: one pull_request_trigger — attribute (array) syntax.
  triggers = [{
    pull_request_trigger = [{
      artifact_alias  = "_build"
      target_branches = ["refs/heads/main"]
      tags            = ["ready"]
    }]
  }]

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agentless job"
      rank       = 1
      phase_type = "runOnServer"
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
`, name, fixture.ProjectID, fixture.BuildDefinitionID)
}
