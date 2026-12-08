package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccReleaseDefinition_complete is the exhaustive acceptance test that exercises
// EVERY non-default option of betterado_release_definition in a single live ADO round-trip:
//   - real agent queue resolved from the test project (not 0)
//   - agent_specification set to "ubuntu-22.04" (non-default; AC2/WI-9)
//   - demands on the agent deploy phase
//   - skip_artifacts_download = true, enable_access_token = true
//   - non-default retention policy
//   - pre/post approvals with approval_options
//   - pre/post deployment gates with a real "Query Work Items" gate referencing a real shared query
//     (AC3/WI-9: a betterado_workitemquery resource creates the query so queryId is non-empty)
//   - cd_artifact_trigger + schedule_trigger with NO branch_filter (AC1/WI-9)
//   - a multiConfiguration parallel_execution deploy phase
//   - a runOnServer agentless deploy phase with a Delay workflow task
//   - definition-level and env-level variables
//   - idempotency (no perpetual diff) verified by ExpectNonEmptyPlan:false (default)
func TestAccReleaseDefinition_complete(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	tfNode := "betterado_release_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetMuxProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseDefinitionComplete(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					// basic existence + name
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttr(tfNode, "description", "Exhaustive acceptance test release definition"),
					resource.TestCheckResourceAttr(tfNode, "release_name_format", "Release-$(rev:r)"),

					// definition-level variable
					resource.TestCheckResourceAttr(tfNode, "variables.%", "1"),

					// artifact block set
					resource.TestCheckResourceAttr(tfNode, "artifact.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "artifact.0.alias", "_build"),
					resource.TestCheckResourceAttr(tfNode, "artifact.0.type", "Build"),
					resource.TestCheckResourceAttr(tfNode, "artifact.0.is_primary", "true"),

					// triggers block
					resource.TestCheckResourceAttr(tfNode, "triggers.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.cd_artifact_trigger.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.cd_artifact_trigger.0.artifact_alias", "_build"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.schedule_trigger.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.schedule_trigger.0.schedule_only_with_changes", "true"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.schedule_trigger.0.start_hours", "2"),
					resource.TestCheckResourceAttr(tfNode, "triggers.0.schedule_trigger.0.time_zone_id", "UTC"),

					// two stages
					resource.TestCheckResourceAttr(tfNode, "stages.#", "2"),

					// --- stages 0: Staging (full feature coverage) ---
					resource.TestCheckResourceAttr(tfNode, "stages.0.name", "Staging"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.rank", "1"),

					// env-level variable
					resource.TestCheckResourceAttr(tfNode, "stages.0.variables.%", "1"),

					// real queue_id set (not 0), agent_specification, demands, skip_artifacts_download, enable_access_token
					// AC2/WI-9: agent_specification persists as "ubuntu-22.04"
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.#", "2"),
					resource.TestCheckResourceAttrSet(tfNode, "stages.0.deploy_phase.0.deployment_input.0.queue_id"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.deployment_input.0.agent_specification", "ubuntu-22.04"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.deployment_input.0.demands.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.deployment_input.0.demands.0", "Agent.Version -gtVersion 2.0"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.deployment_input.0.skip_artifacts_download", "true"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.deployment_input.0.enable_access_token", "true"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.deployment_input.0.timeout_in_minutes", "60"),

					// multiConfiguration parallel_execution
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.deployment_input.0.parallel_execution.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.deployment_input.0.parallel_execution.0.type", "multiConfiguration"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.deployment_input.0.parallel_execution.0.max_number_of_agents", "2"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.deployment_input.0.parallel_execution.0.multipliers.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.deployment_input.0.parallel_execution.0.multipliers.0", "Configuration"),

					// runOnServer agentless phase (phase 1)
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.1.phase_type", "runOnServer"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.1.workflow_task.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.1.workflow_task.0.task_id", "28782b92-5e8e-4458-9751-a71cd1492bae"),

					// environment_options non-default
					resource.TestCheckResourceAttr(tfNode, "stages.0.environment_options.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.environment_options.0.email_notification_type", "Always"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.environment_options.0.publish_deployment_status", "true"),

					// retention_policy non-default
					resource.TestCheckResourceAttr(tfNode, "stages.0.retention_policy.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.retention_policy.0.days_to_keep", "14"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.retention_policy.0.releases_to_keep", "5"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.retention_policy.0.retain_build", "false"),

					// pre_deploy_approval with approval_options
					resource.TestCheckResourceAttr(tfNode, "stages.0.pre_deploy_approval.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.pre_deploy_approval.0.approver.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.pre_deploy_approval.0.approval_options.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.pre_deploy_approval.0.approval_options.0.release_creator_can_be_approver", "true"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.pre_deploy_approval.0.approval_options.0.timeout_in_minutes", "720"),

					// post_deploy_approval
					resource.TestCheckResourceAttr(tfNode, "stages.0.post_deploy_approval.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.post_deploy_approval.0.approver.#", "1"),

					// pre_deployment_gates with gate task
					resource.TestCheckResourceAttr(tfNode, "stages.0.pre_deployment_gates.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.pre_deployment_gates.0.gates_options.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.pre_deployment_gates.0.gates_options.0.is_enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.pre_deployment_gates.0.gate.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.pre_deployment_gates.0.gate.0.task.0.task_id", "f1e4b0e6-017e-4819-8a48-ef19ae96e289"),

					// post_deployment_gates with gate task
					resource.TestCheckResourceAttr(tfNode, "stages.0.post_deployment_gates.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.post_deployment_gates.0.gates_options.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.post_deployment_gates.0.gates_options.0.is_enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.post_deployment_gates.0.gate.#", "1"),

					// --- stages 1: Production (condition on environment state) ---
					resource.TestCheckResourceAttr(tfNode, "stages.1.name", "Production"),
					resource.TestCheckResourceAttr(tfNode, "stages.1.rank", "2"),
					resource.TestCheckResourceAttr(tfNode, "stages.1.condition.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.1.condition.0.condition_type", "environmentState"),

					// checkReleaseDefinitionHasGates verifies gates#>0 via the API
					checkReleaseDefinitionHasGates(),
					// checkReleaseDefinitionQueueSet verifies queue_id != 0 via the API
					checkReleaseDefinitionQueueSet(),
					// checkReleaseDefinitionAgentSpecification verifies agentSpecification.identifier persisted (AC2/WI-9)
					checkReleaseDefinitionAgentSpecification("ubuntu-22.04"),
				),
			},
			// AC3/WI-5: second step verifies idempotency — no diff (ExpectNonEmptyPlan: false).
			{
				Config:             hclReleaseDefinitionComplete(name, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccReleaseDefinition_blockSyntax verifies that a release definition created
// with block syntax (stages { … }, deploy_phase { … }, etc.) correctly applies,
// reads back, and produces no perpetual diff (idempotency).
//
// AC1: test uses block syntax HCL — no array syntax fixtures.
// AC2: terraform apply succeeds, stages.0.name = "Production" is readable, idempotency
// re-plan produces no diff (ExpectNonEmptyPlan: false), and terraform destroy completes cleanly.
func TestAccReleaseDefinition_blockSyntax(t *testing.T) {
	fixture := SharedReleaseFixture(t)

	name := testutils.GenerateResourceName()
	tfNode := "betterado_release_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetMuxProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionDestroyed,
		Steps: []resource.TestStep{
			// Step 1: apply with stages block syntax and assert read-back.
			{
				Config: hclReleaseDefinitionBlockSyntax(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(tfNode, "stages.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.name", "Production"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.name", "Agent job"),
					// Capture live demo evidence (a real REST GET) while the resource
					// is live, before destroy — forge demo render back-fills it into
					// demo.json. Best-effort; never fails the test.
					captureReleaseEvidence(tfNode),
				),
			},
			// Step 2: idempotency — re-plan must produce no diff.
			{
				Config:             hclReleaseDefinitionBlockSyntax(name, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
