//go:build (all || resource_release_definition) && !exclude_resource_release_definition

package acceptancetests

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseDefinitionStepsStageHCL is a stage with a real approver before the deployment (its notification flag set as
// given) and a gates step before and after it.
func releaseDefinitionStepsStageHCL(fixture SharedFixtureResult, notify bool) string {
	gate := fmt.Sprintf(`[{
      gates_options = [{
        is_enabled               = true
        timeout                  = 60
        sampling_interval        = 5
        stabilization_time       = 0
        minimum_success_duration = 0
      }]
      gate = [{
        task = [{
          display_name = "Query Work Items"
          task_id      = "f1e4b0e6-017e-4819-8a48-ef19ae96e289"
          version_spec = "0.*"
          enabled      = true
          inputs = {
            queryId = %q
          }
        }]
      }]
    }]`, fixture.WorkItemQueryID)
	return fmt.Sprintf(`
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

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id                 = %[1]q
        rank               = 1
        is_notification_on = %[2]t
      }]
    }]

    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    pre_deployment_gates  = %[3]s
    post_deployment_gates = %[3]s
  }]
  force_delete = true
`, fixture.ApproverID, notify, gate)
}

// releaseDefinitionStepsCheckLive asserts what the service holds for the approval and gates steps of the definition of
// the state, and that the state carries the very ids the service gave them.
func releaseDefinitionStepsCheckLive(notify bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[releaseDefinitionExtNode]
		if !ok {
			return fmt.Errorf("%s not in state", releaseDefinitionExtNode)
		}
		def, err := releaseDefinitionExtLiveDefinition(s)
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-release_definition",
			fmt.Sprintf("https://vsrm.dev.azure.com/%s/_apis/release/definitions/%s", res.Primary.Attributes["project_id"], res.Primary.ID), def)
		if def.Environments == nil || len(*def.Environments) != 1 {
			return fmt.Errorf("service holds environments %v, want one", def.Environments)
		}
		env := (*def.Environments)[0]
		if env.PreDeployApprovals == nil || env.PreDeployApprovals.Approvals == nil || len(*env.PreDeployApprovals.Approvals) != 1 {
			return fmt.Errorf("service holds pre-deploy approvals %+v, want one", env.PreDeployApprovals)
		}
		step := (*env.PreDeployApprovals.Approvals)[0]
		if got := converter.ToBool(step.IsNotificationOn, false); got != notify {
			return fmt.Errorf("service holds isNotificationOn %t, want %t", got, notify)
		}
		if step.Id == nil {
			return fmt.Errorf("service holds no id for the approval step")
		}
		checks := []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.pre_deploy_approval.0.approver.0.step_id", strconv.Itoa(*step.Id)),
		}
		pre, post := env.PreDeploymentGates, env.PostDeploymentGates
		if pre == nil || pre.Id == nil || post == nil || post.Id == nil {
			return fmt.Errorf("service holds no id for a gates step: pre %+v post %+v", pre, post)
		}
		checks = append(
			checks,
			resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.pre_deployment_gates.0.id", strconv.Itoa(*pre.Id)),
			resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.post_deployment_gates.0.id", strconv.Itoa(*post.Id)),
		)
		for i, g := range *pre.Gates {
			if converter.ToBool(g.IsGenerated, false) {
				return fmt.Errorf("service holds the authored gate %d as generated", i)
			}
		}
		return resource.ComposeTestCheckFunc(checks...)(s)
	}
}

// TestAccReleaseDefinition_approvalStepsAndGates covers the notification flag of an approver (written), the ids of the
// approval and the gates steps and the generated flag of a gate (read): set a non-default flag, read everything back,
// import, change the flag.
func TestAccReleaseDefinition_approvalStepsAndGates(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	config := func(notify bool) string {
		return releaseDefinitionExtConfig(name, fixture, "", "", releaseDefinitionStepsStageHCL(fixture, notify))
	}
	approver := "stages.0.pre_deploy_approval.0.approver.0."
	setChecks := func(notify bool) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			checkReleaseDefinitionExists(name),
			resource.TestCheckResourceAttr(releaseDefinitionExtNode, approver+"is_notification_on", strconv.FormatBool(notify)),
			resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, approver+"step_id"),
			resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, "stages.0.post_deploy_approval.0.approver.0.step_id"),
			resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.post_deploy_approval.0.approver.0.is_notification_on", "false"),
			resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, "stages.0.pre_deployment_gates.0.id"),
			resource.TestCheckResourceAttrSet(releaseDefinitionExtNode, "stages.0.post_deployment_gates.0.id"),
			resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.pre_deployment_gates.0.gate.0.is_generated", "false"),
			resource.TestCheckResourceAttr(releaseDefinitionExtNode, "stages.0.post_deployment_gates.0.gate.0.is_generated", "false"),
			releaseDefinitionStepsCheckLive(notify),
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionExtCheckDestroyed,
		Steps: []resource.TestStep{
			{Config: config(true), Check: setChecks(true)},
			{Config: config(true), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            releaseDefinitionExtNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(releaseDefinitionExtNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"force_delete"},
			},
			{Config: config(false), Check: setChecks(false)},
			{Config: config(false), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
