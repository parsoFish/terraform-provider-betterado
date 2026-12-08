package acceptancetests

import (
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccReleaseDefinition_basic tests creating, importing, and destroying a release definition
// with array syntax HCL and a Build artifact with definition_reference.
//
// AC1/WI-6: uses array syntax for stages and artifact, UUID-prefixed name, non-default stage
// name "Production", deploy_phase with rank=1, one artifact with definition_reference,
// idempotency step (ExpectNonEmptyPlan:false), CheckDestroy via API 404, captureReleaseEvidence.
// AC2/WI-6: partial-stages step (omitting workflow_task + all approval/gate blocks)
// produces no perpetual diff. Evidence to release-def-partial-stages.json.
// AC3/WI-6: partial-variables step (omitting is_secret/allow_override) produces no
// perpetual diff. Evidence to release-def-partial-variables.json.
// AC4/WI-6: artifact with minimal definition_reference keys — ADO-added keys are filtered.
// Evidence to release-def-artifact-filter.json.
func TestAccReleaseDefinition_basic(t *testing.T) {
	fixture := SharedReleaseFixture(t)

	// UUID-prefixed name (AC1): first 8 chars of a new UUID + random suffix.
	name := uuid.New().String()[:8] + "-" + testutils.GenerateResourceName()
	tfNode := "betterado_release_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetMuxProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionDestroyed,
		Steps: []resource.TestStep{
			// Step 1: apply array-syntax HCL with artifact + definition_reference (AC1/AC4).
			{
				Config: hclReleaseDefinitionBasicArraySyntax(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "revision"),
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttr(tfNode, "path", `\`),
					resource.TestCheckResourceAttr(tfNode, "stages.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.name", "Production"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.rank", "1"),
					resource.TestCheckResourceAttr(tfNode, "artifact.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "artifact.0.alias", "_build"),
					// AC4/WI-6: capture live evidence (a real vsrm REST GET) before destroy
					// so forge demo render can back-fill it into demo.json. Best-effort.
					captureReleaseEvidence(tfNode),
					// AC4/WI-6: artifact-filter evidence — artifact_reference has no ADO-added keys.
					captureArtifactFilterEvidence(tfNode),
				),
			},
			// Step 2: import + verify all state attributes match.
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Step 3: idempotency — re-plan after apply+import must produce no diff (AC1/WI-6).
			{
				Config:             hclReleaseDefinitionBasicArraySyntax(name, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 4: partial-stages — omit workflow_task + all approval/gate blocks (AC2/WI-6).
			{
				Config: hclReleaseDefinitionPartialStages(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(tfNode, "stages.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.name", "Production"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.rank", "1"),
					capturePartialStagesEvidence(tfNode),
				),
			},
			// Step 5: idempotency for partial-stages — must produce no diff (AC2/WI-6).
			{
				Config:             hclReleaseDefinitionPartialStages(name, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 6: partial-variables — omit is_secret + allow_override (AC3/WI-6).
			{
				Config: hclReleaseDefinitionPartialVariables(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					capturePartialVariablesEvidence(tfNode),
				),
			},
			// Step 7: idempotency for partial-variables — must produce no diff (AC3/WI-6).
			{
				Config:             hclReleaseDefinitionPartialVariables(name, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccReleaseDefinition_import is a dedicated standalone import test for betterado_release_definition.
//
// Step 1 (Create): Applies hclReleaseDefinitionBasicFixture to create a release definition
// in the SharedReleaseFixture project — no inline betterado_project block needed.
// Step 2 (Import): Imports the resource by project_id/definition_id using
// ComputeProjectQualifiedResourceImportID; ImportStateVerify: true confirms all state attributes match.
// Step 3 (Idempotency): PlanOnly: true confirms no perpetual diff after import.
//
// AC1: dedicated import test passes live (TF_ACC=1), imported state matches created state
// (ImportStateVerify: true), re-plan produces no diff.
// AC2: import step uses ComputeProjectQualifiedResourceImportID (tfhelper.ImportProjectQualifiedResource
// is the wired importer), all attributes match after import with no RequiredDuringImport errors.
func TestAccReleaseDefinition_import(t *testing.T) {
	fixture := SharedReleaseFixture(t)

	name := testutils.GenerateResourceName()
	tfNode := "betterado_release_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetMuxProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionDestroyed,
		Steps: []resource.TestStep{
			// Step 1: create a minimal release definition using the fixture project.
			{
				Config: hclReleaseDefinitionBasicFixture(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "revision"),
				),
			},
			// Step 2: import by project_id/definition_id; verify all state attributes match.
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Step 3: idempotency — re-plan after import must produce no diff.
			{
				Config:             hclReleaseDefinitionBasicFixture(name, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccReleaseDefinition_withDeploymentInput tests that deployment_input (queue_id) is correctly
// sent to and read back from the API.
func TestAccReleaseDefinition_withDeploymentInput(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	tfNode := "betterado_release_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetMuxProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseDefinitionWithDeploymentInput(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.deployment_input.#", "1"),
					resource.TestCheckResourceAttrSet(tfNode, "stages.0.deploy_phase.0.deployment_input.0.queue_id"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.deployment_input.0.condition", "succeeded()"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.deploy_phase.0.deployment_input.0.timeout_in_minutes", "0"),
				),
			},
		},
	})
}

// TestAccReleaseDefinition_withApprovalOptions tests approval_options on pre/post approvals.
func TestAccReleaseDefinition_withApprovalOptions(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	tfNode := "betterado_release_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetMuxProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseDefinitionWithApprovalOptions(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(tfNode, "stages.0.pre_deploy_approval.0.approval_options.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.pre_deploy_approval.0.approval_options.0.release_creator_can_be_approver", "false"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.pre_deploy_approval.0.approval_options.0.timeout_in_minutes", "1440"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.pre_deploy_approval.0.approval_options.0.execution_order", "beforeGates"),
				),
			},
		},
	})
}

// TestAccReleaseDefinition_withEnvironmentOptions tests environment_options and execution_policy blocks.
func TestAccReleaseDefinition_withEnvironmentOptions(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	tfNode := "betterado_release_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetMuxProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseDefinitionWithEnvironmentOptions(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(tfNode, "stages.0.environment_options.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.environment_options.0.publish_deployment_status", "true"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.environment_options.0.email_notification_type", "OnlyOnFailure"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.execution_policy.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.execution_policy.0.concurrency_count", "1"),
					resource.TestCheckResourceAttr(tfNode, "stages.0.execution_policy.0.queue_depth_count", "0"),
				),
			},
		},
	})
}

// TestAccReleaseDefinition_update tests that a release definition can be updated (triggers revision
// increment and verifies no revision conflicts).
func TestAccReleaseDefinition_update(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	updatedName := name + "-updated"
	tfNode := "betterado_release_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetMuxProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseDefinitionBasic(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					resource.TestCheckResourceAttr(tfNode, "name", name),
				),
			},
			{
				Config: hclReleaseDefinitionBasic(updatedName, fixture),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(updatedName),
					resource.TestCheckResourceAttr(tfNode, "name", updatedName),
					resource.TestCheckResourceAttrSet(tfNode, "revision"),
				),
			},
		},
	})
}
